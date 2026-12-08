package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	certificatePageSize = 1000
	syncOperationLimit  = 8 * time.Minute
)

type syncConfig struct {
	site     string
	certPath string
	keyPath  string
	apply    bool
	cdnNames []string
}

type localCertificate struct {
	leaf     *x509.Certificate
	chainPEM string
	keyPEM   string
}

func main() {
	config, err := parseSyncConfig(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Print(err)
		os.Exit(2)
	}
	cert, err := readLocalCertificate(config)
	if err != nil {
		log.Fatal(err)
	}
	call, err := newAPICall()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := syncCertificates(ctx, call, config, cert); err != nil {
		log.Fatal(err)
	}
}

func parseSyncConfig(args []string, output io.Writer) (syncConfig, error) {
	var config syncConfig
	flags := flag.NewFlagSet("ssl-sync", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&config.site, "site", "", "site domain (aoe.top or glossmod.com)")
	flags.StringVar(&config.certPath, "cert", "", "PEM leaf certificate and intermediate chain")
	flags.StringVar(&config.keyPath, "key", "", "PEM private key")
	flags.BoolVar(&config.apply, "apply", false, "upload and deploy the certificate")
	if err := flags.Parse(args); err != nil {
		return syncConfig{}, err
	}
	if flags.NArg() != 0 || config.certPath == "" || config.keyPath == "" {
		return syncConfig{}, errors.New("usage: ssl-sync -site aoe.top|glossmod.com -cert /path/fullchain.pem -key /path/key.pem [-apply]")
	}
	switch config.site {
	case "aoe.top":
		config.cdnNames = []string{"*.aoe.top"}
	case "glossmod.com":
		config.cdnNames = []string{"*.glossmod.com", "glossmod.com"}
	default:
		return syncConfig{}, errors.New("-site must be aoe.top or glossmod.com")
	}
	return config, nil
}

func readLocalCertificate(config syncConfig) (localCertificate, error) {
	chain, err := os.ReadFile(config.certPath)
	if err != nil {
		return localCertificate{}, fmt.Errorf("read certificate chain: %w", err)
	}
	key, err := os.ReadFile(config.keyPath)
	if err != nil {
		return localCertificate{}, fmt.Errorf("read private key: %w", err)
	}
	return validateLocalCertificate(config.site, chain, key, nil, time.Now())
}

func validateLocalCertificate(site string, chain, key []byte, roots *x509.CertPool, now time.Time) (localCertificate, error) {
	var certs []*x509.Certificate
	var canonicalChain bytes.Buffer
	for rest := bytes.TrimSpace(chain); len(rest) > 0; rest = bytes.TrimSpace(rest) {
		if !bytes.HasPrefix(rest, []byte("-----BEGIN CERTIFICATE-----")) {
			return localCertificate{}, errors.New("certificate chain must contain only PEM certificates")
		}
		block, next := pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) > 0 {
			return localCertificate{}, errors.New("invalid PEM certificate in chain")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return localCertificate{}, fmt.Errorf("parse certificate in chain: %w", err)
		}
		certs = append(certs, cert)
		if err := pem.Encode(&canonicalChain, block); err != nil {
			return localCertificate{}, fmt.Errorf("encode certificate in chain: %w", err)
		}
		rest = next
	}
	if len(certs) < 2 {
		return localCertificate{}, errors.New("certificate chain must include the leaf and its intermediate certificates")
	}
	leaf := certs[0]
	if leaf.IsCA || now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return localCertificate{}, errors.New("leaf certificate is not currently valid for deployment")
	}
	if err := validateCertificateNames(site, leaf); err != nil {
		return localCertificate{}, err
	}
	intermediates := x509.NewCertPool()
	for i, cert := range certs[1:] {
		if err := certs[i].CheckSignatureFrom(cert); err != nil {
			return localCertificate{}, fmt.Errorf("certificate %d does not sign the preceding certificate: %w", i+2, err)
		}
		intermediates.AddCert(cert)
	}
	verified, err := leaf.Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	if err != nil {
		return localCertificate{}, fmt.Errorf("verify certificate against trusted roots: %w", err)
	}
	for _, path := range verified {
		if len(path) >= 3 && len(certs) >= len(path)-1 && slices.EqualFunc(path[1:len(path)-1], certs[1:len(path)-1], (*x509.Certificate).Equal) {
			trimmedKey := bytes.TrimSpace(key)
			keyBlock, trailing := pem.Decode(trimmedKey)
			if keyBlock == nil || !bytes.HasPrefix(trimmedKey, []byte("-----BEGIN "+keyBlock.Type+"-----")) || len(bytes.TrimSpace(trailing)) != 0 {
				return localCertificate{}, errors.New("private key file must contain a single PEM private key")
			}
			key = pem.EncodeToMemory(keyBlock)
			if _, err := tls.X509KeyPair(canonicalChain.Bytes(), key); err != nil {
				return localCertificate{}, fmt.Errorf("load matching TLS private key: %w", err)
			}
			return localCertificate{leaf: leaf, chainPEM: canonicalChain.String(), keyPEM: string(key)}, nil
		}
	}
	return localCertificate{}, errors.New("certificate chain does not contain a trusted intermediate path")
}

func validateCertificateNames(site string, leaf *x509.Certificate) error {
	var wildcard, apex bool
	for _, name := range leaf.DNSNames {
		switch strings.ToLower(name) {
		case "*." + site:
			wildcard = true
		case site:
			apex = true
		default:
			return fmt.Errorf("certificate has DNS SAN %q outside the %s certificate policy", name, site)
		}
	}
	if !wildcard || (site == "glossmod.com" && !apex) {
		return fmt.Errorf("certificate DNS SANs do not meet the policy for %s", site)
	}
	// X.509 parsing ignores GeneralName types it does not recognize.
	// Parse the SAN sequence to ensure every entry is a DNS name.
	for _, extension := range leaf.Extensions {
		if !extension.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 17}) {
			continue
		}
		var names []asn1.RawValue
		if rest, err := asn1.Unmarshal(extension.Value, &names); err != nil || len(rest) != 0 {
			return errors.New("invalid certificate SAN extension")
		}
		for _, name := range names {
			if name.Class != asn1.ClassContextSpecific || name.Tag != 2 || name.IsCompound {
				return errors.New("certificate SAN extension must contain only DNS names")
			}
		}
	}
	return nil
}

func syncCertificates(ctx context.Context, call apiCall, config syncConfig, cert localCertificate) error {
	log.Printf("%s certificate SANs %q valid through %s (apply=%t)", config.site, cert.leaf.DNSNames, cert.leaf.NotAfter.UTC().Format(time.RFC3339), config.apply)
	newID, err := findOrUploadCertificate(ctx, call, config, cert)
	if err != nil {
		return err
	}
	if newID != "" {
		log.Printf("%s target Tencent Cloud certificate %q", config.site, newID)
		var target cloudCertificate
		if err := call(ctx, "DescribeCertificate", map[string]string{"CertificateId": newID}, &target); err != nil {
			return fmt.Errorf("describe target certificate %q: %w", newID, err)
		}
		now := time.Now()
		begin, end := target.validity()
		if target.Status != 1 || target.CertificateId != newID || !begin.Equal(cert.leaf.NotBefore) || !end.Equal(cert.leaf.NotAfter) || now.Before(begin) || !now.Before(end) {
			return fmt.Errorf("target certificate %q is not ready or its cloud metadata does not match the local certificate", newID)
		}
		if len(target.SubjectAltName) > 0 {
			for _, name := range target.SubjectAltName {
				if !slices.ContainsFunc(cert.leaf.DNSNames, func(localName string) bool { return strings.EqualFold(localName, name) }) {
					return fmt.Errorf("target certificate %q has unexpected DNS name %q", newID, name)
				}
			}
		}
	} else {
		log.Printf("%s certificate would be uploaded", config.site)
	}

	cdnCtx, cancelCDN := context.WithTimeout(ctx, syncOperationLimit)
	cdnErr := reconcileCDN(cdnCtx, call, config.cdnNames, newID, config.apply)
	cancelCDN()
	if cdnErr != nil {
		cdnErr = fmt.Errorf("reconcile CDN for %s: %w", config.site, cdnErr)
	}
	return errors.Join(cdnErr, reconcileOldCertificates(ctx, call, config, cert.leaf, newID))
}

func findOrUploadCertificate(ctx context.Context, call apiCall, config syncConfig, cert localCertificate) (string, error) {
	checked, err := checkCloudCertificate(ctx, call, cert.chainPEM)
	if err != nil {
		return "", fmt.Errorf("check existing Tencent Cloud certificate: %w", err)
	}
	if checked != "" || !config.apply {
		return checked, nil
	}
	request := struct {
		CertificatePublicKey  string
		CertificatePrivateKey string
		CertificateType       string
		Repeatable            bool
	}{cert.chainPEM, cert.keyPEM, "SVR", false}
	var uploaded struct{ CertificateId, RepeatCertId string }
	if err := call(ctx, "UploadCertificate", request, &uploaded); err != nil {
		// A concurrent upload or an interrupted response can leave the certificate stored.
		if existing, lookupErr := checkCloudCertificate(ctx, call, cert.chainPEM); lookupErr == nil && existing != "" {
			return existing, nil
		}
		return "", fmt.Errorf("upload Tencent Cloud certificate: %w", err)
	}
	if uploaded.RepeatCertId != "" {
		return uploaded.RepeatCertId, nil
	}
	if uploaded.CertificateId == "" {
		return "", errors.New("Tencent Cloud did not return an uploaded or existing certificate ID")
	}
	return uploaded.CertificateId, nil
}

func checkCloudCertificate(ctx context.Context, call apiCall, chainPEM string) (string, error) {
	var result struct{ RepeatCertId string }
	if err := call(ctx, "CheckCertificateExist", map[string]string{"CertificatePublicKey": chainPEM}, &result); err != nil {
		return "", err
	}
	return result.RepeatCertId, nil
}

type cloudCertificate struct {
	CertificateId  string
	Domain         string
	CertSANs       []string
	SubjectAltName []string
	Status         int
	CertBeginTime  string
	CertEndTime    string
}

func (cert cloudCertificate) validity() (time.Time, time.Time) {
	return parseCDNCertTime(cert.CertBeginTime), parseCDNCertTime(cert.CertEndTime)
}

func listCloudCertificates(ctx context.Context, call apiCall) ([]cloudCertificate, error) {
	var all []cloudCertificate
	seen := make(map[string]bool)
	for offset, total := 0, 0; ; {
		var page struct {
			TotalCount   *int
			Certificates []cloudCertificate
		}
		params := struct {
			Limit           int
			Offset          int
			CertificateType string
		}{certificatePageSize, offset, "SVR"}
		if err := call(ctx, "DescribeCertificates", params, &page); err != nil {
			return all, fmt.Errorf("list Tencent Cloud certificates at offset %d: %w", offset, err)
		}
		if page.TotalCount == nil || *page.TotalCount < 0 {
			return all, errors.New("certificate list has no valid total count")
		}
		total = max(total, *page.TotalCount)
		countBeforePage := len(all)
		for _, cert := range page.Certificates {
			if cert.CertificateId == "" {
				return all, errors.New("certificate list contains a record with no ID")
			}
			if !seen[cert.CertificateId] {
				all = append(all, cert)
				seen[cert.CertificateId] = true
			}
		}
		if len(all) >= total {
			return all, nil
		}
		if len(all) == countBeforePage {
			return all, fmt.Errorf("certificate inventory returned %d of %d certificates", len(all), total)
		}
		offset += len(page.Certificates)
	}
}

func reconcileOldCertificates(ctx context.Context, call apiCall, config syncConfig, leaf *x509.Certificate, newID string) error {
	inventory, cancelInventory := context.WithTimeout(ctx, syncOperationLimit)
	listed, err := listCloudCertificates(inventory, call)
	cancelInventory()
	var problems []error
	if err != nil {
		problems = append(problems, err)
	}
	for _, old := range listed {
		if ctx.Err() != nil {
			problems = append(problems, ctx.Err())
			break
		}
		if old.CertificateId == newID || !cloudCertificateMentionsSite(old, config.site) {
			continue
		}
		begin, end := old.validity()
		if !validCDNCertDates(begin, end) && old.Status != 1 && old.Status != 3 {
			continue
		}
		operation, cancel := context.WithTimeout(ctx, syncOperationLimit)
		err := reconcileOldCertificate(operation, call, config.apply, leaf, newID, old)
		cancel()
		if err != nil {
			problems = append(problems, fmt.Errorf("reconcile certificate %q: %w", old.CertificateId, err))
		}
	}
	return errors.Join(problems...)
}

func cloudCertificateMentionsSite(cert cloudCertificate, site string) bool {
	matches := func(name string) bool {
		name = normalizeCDNDomain(name)
		return name == site || strings.HasSuffix(name, "."+site)
	}
	if matches(cert.Domain) {
		return true
	}
	for _, names := range [][]string{cert.CertSANs, cert.SubjectAltName} {
		for _, name := range names {
			if matches(name) {
				return true
			}
		}
	}
	return false
}

func reconcileOldCertificate(ctx context.Context, call apiCall, apply bool, newLeaf *x509.Certificate, newID string, listed cloudCertificate) error {
	oldID := listed.CertificateId
	var detail cloudCertificate
	if err := call(ctx, "DescribeCertificate", map[string]string{"CertificateId": oldID}, &detail); err != nil {
		return err
	}
	if detail.CertificateId != oldID {
		return errors.New("unexpected certificate ID in returned metadata")
	}
	if len(listed.CertSANs) == 0 && len(listed.SubjectAltName) == 0 && len(detail.SubjectAltName) == 0 {
		return errors.New("cloud metadata did not provide a complete SAN list")
	}
	var commonNames []string
	for _, name := range []string{listed.Domain, detail.Domain} {
		if name != "" {
			commonNames = append(commonNames, name)
		}
	}
	for _, names := range [][]string{listed.CertSANs, listed.SubjectAltName, detail.SubjectAltName, commonNames} {
		for _, name := range names {
			if newLeaf.VerifyHostname(normalizeCDNDomain(name)) != nil {
				log.Printf("certificate %q has SAN %q outside the replacement certificate's coverage", oldID, name)
				return nil
			}
		}
	}
	begin, end := detail.validity()
	if !validCDNCertDates(begin, end) {
		return errors.New("cloud metadata did not provide valid certificate dates")
	}
	if !newLeaf.NotBefore.After(begin) || !newLeaf.NotAfter.After(end) {
		log.Printf("keeping certificate %q with validity %s to %s", oldID, begin.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339))
		return nil
	}
	if !apply {
		bindings, err := discoverBindings(ctx, call, oldID)
		for _, binding := range bindings {
			if binding.ResourceType != "cdn" {
				log.Printf("certificate %q would replace %d %s bindings in region %q", oldID, binding.Count, binding.ResourceType, binding.Region)
			}
		}
		return err
	}
	if !time.Now().Before(newLeaf.NotAfter) {
		return errors.New("local target certificate expired during reconciliation")
	}
	log.Printf("reconciling bindings from certificate %q to %q", oldID, newID)
	return migrate(ctx, call, oldID, newID, true)
}
