package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	cdnPageSize     = 100
	cdnDeployBatch  = 50
	cdnDeployWait   = 5 * time.Minute
	cdnPollInterval = 5 * time.Second
)

type cdnCertificate struct {
	CertId      string
	Certificate string
	DeployTime  string
	ExpireTime  string
}

type cdnDomainConfig struct {
	ResourceId string
	Domain     string
	Status     string
	Disable    string
	Readonly   string
	Https      struct {
		Switch    string
		SslStatus string
		CertInfo  cdnCertificate
	}
	HttpsBilling struct{ Switch string }
}

type cdnDomainFilter struct {
	Name  string
	Value []string
	Fuzzy bool
}

type cdnInstance struct {
	Domain             string
	Status             string
	HttpsBillingSwitch string
}

type cdnCertDates struct {
	begin time.Time
	end   time.Time
}

type cdnCertLookup struct {
	dates cdnCertDates
	err   error
}

func reconcileCDN(ctx context.Context, call apiCall, names []string, newID string, apply bool) error {
	if len(names) == 0 || (apply && newID == "") {
		return errors.New("CDN reconciliation requires certificate names and a certificate ID to deploy")
	}

	filters := make(map[string]bool)
	for _, name := range names {
		root, wildcard := strings.CutPrefix(normalizeCDNDomain(name), "*.")
		if root == "" || strings.ContainsAny(root, "*|") {
			return fmt.Errorf("invalid CDN certificate name %q", name)
		}
		filters[root] = filters[root] || wildcard
	}

	domains := make(map[string]cdnDomainConfig)
	for _, root := range slices.Sorted(maps.Keys(filters)) {
		filter := cdnDomainFilter{Name: "domain", Value: []string{root}, Fuzzy: filters[root]}
		configs, err := describeCDNConfigs(ctx, call, filter)
		if err != nil {
			return err
		}
		for _, config := range configs {
			if cdnNameMatches(names, config.Domain) {
				config.Domain = normalizeCDNDomain(config.Domain)
				domains[config.Domain] = config
			}
		}
	}

	var target cdnCertDates
	var problems []error
	instances := make(map[string]cdnInstance)
	if newID != "" {
		var err error
		target, err = describeCDNCertDates(ctx, call, newID, true)
		if err != nil {
			return err
		}
		instances, err = describeCDNInstances(ctx, call, newID, names)
		if err != nil {
			return err
		}
		var missing []string
		for name := range instances {
			if _, found := domains[name]; !found {
				missing = append(missing, name)
			}
		}
		slices.Sort(missing)
		configs, err := readCDNHosts(ctx, call, missing)
		if err != nil {
			return err
		}
		maps.Copy(domains, configs)
		for _, name := range missing {
			instance := instances[name]
			if _, found := domains[name]; !found && (instance.Status == "online" || instance.Status == "normal") {
				problems = append(problems, fmt.Errorf("CDN instance %q has no readable domain configuration", name))
			}
		}
	}

	var targets []string
	var candidates int
	validities := make(map[string]cdnCertLookup)
	for _, name := range slices.Sorted(maps.Keys(domains)) {
		config := domains[name]
		if !config.canReplaceCDNCert() {
			continue
		}
		current := config.Https.CertInfo
		if newID == "" {
			log.Printf("CDN candidate %s currently uses certificate %q (expires %s)", name, current.CertId, current.ExpireTime)
			candidates++
			continue
		}
		replace, err := checkCDNCertReplacement(ctx, call, name, current, newID, target, validities)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if !replace {
			continue
		}
		billing, err := cdnBillingSwitch(config, instances[name])
		if err != nil {
			problems = append(problems, err)
			continue
		}
		targets = append(targets, name+"|"+billing)
	}

	if newID == "" {
		log.Printf("CDN inventory found %d candidate domains with HTTPS enabled across %d matching domain configurations", candidates, len(domains))
		return nil
	}
	log.Printf("CDN certificate %q: %d matching domain configurations, %d to replace", newID, len(domains), len(targets))
	if len(targets) > 0 {
		log.Printf("CDN certificate %q targets %v", newID, targets)
	}
	if !apply || len(targets) == 0 {
		return errors.Join(problems...)
	}
	for batch := range slices.Chunk(targets, cdnDeployBatch) {
		confirmed, err := confirmCDNTargets(ctx, call, domains, batch, newID)
		if err != nil {
			problems = append(problems, err)
		}
		if len(confirmed) == 0 {
			continue
		}
		if !time.Now().Before(target.end) {
			problems = append(problems, fmt.Errorf("CDN target certificate %q expired during deployment", newID))
			break
		}
		if err := deployCDNCertificate(ctx, call, newID, confirmed); err != nil {
			problems = append(problems, err)
			break
		}
	}
	return errors.Join(problems...)
}

func checkCDNCertReplacement(ctx context.Context, call apiCall, domain string, current cdnCertificate, newID string, target cdnCertDates, validities map[string]cdnCertLookup) (bool, error) {
	if current.CertId == newID {
		return false, nil
	}
	var dates cdnCertDates
	switch {
	case current.CertId != "":
		// CDN DeployTime can reflect when the certificate was attached to a domain.
		cached, found := validities[current.CertId]
		if !found {
			cached.dates, cached.err = describeCDNCertDates(ctx, call, current.CertId, false)
			validities[current.CertId] = cached
		}
		if cached.err != nil {
			return false, fmt.Errorf("CDN domain %s has unknown current certificate validity: %w", domain, cached.err)
		}
		dates = cached.dates
	case strings.TrimSpace(current.Certificate) != "":
		var err error
		dates, err = parseCDNCertificatePEM(current.Certificate)
		if err != nil {
			return false, fmt.Errorf("CDN domain %s has unknown current certificate validity: %w", domain, err)
		}
	default:
		// Expiry alone proves precedence when the two certificates cannot overlap.
		end := parseCDNCertTime(current.ExpireTime)
		if !end.IsZero() && !end.After(target.begin) {
			return true, nil
		}
	}
	if !validCDNCertDates(dates.begin, dates.end) {
		return false, fmt.Errorf("CDN domain %s has unknown current certificate validity", domain)
	}
	if !target.begin.After(dates.begin) || !target.end.After(dates.end) {
		log.Printf("CDN keeps certificate %q at %s (valid %s to %s)", current.CertId, domain, dates.begin, dates.end)
		return false, nil
	}
	return true, nil
}

func parseCDNCertificatePEM(chain string) (cdnCertDates, error) {
	block, _ := pem.Decode([]byte(chain))
	if block == nil || block.Type != "CERTIFICATE" {
		return cdnCertDates{}, errors.New("CDN did not return a PEM server certificate")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return cdnCertDates{}, fmt.Errorf("parse CDN server certificate: %w", err)
	}
	if leaf.IsCA {
		return cdnCertDates{}, errors.New("CDN certificate chain does not start with a leaf certificate")
	}
	return cdnCertDates{begin: leaf.NotBefore, end: leaf.NotAfter}, nil
}

func cdnBillingSwitch(config cdnDomainConfig, instance cdnInstance) (string, error) {
	billing := config.HttpsBilling.Switch
	if billing == "" {
		billing = instance.HttpsBillingSwitch
	}
	switch billing {
	case "on", "1":
		return "on", nil
	case "off", "0":
		return "off", nil
	default:
		return "", fmt.Errorf("CDN domain %s has unknown HTTPS billing switch %q", config.Domain, billing)
	}
}

func confirmCDNTargets(ctx context.Context, call apiCall, previous map[string]cdnDomainConfig, targets []string, certID string) ([]string, error) {
	domains := make([]string, 0, len(targets))
	for _, target := range targets {
		name, _, _ := strings.Cut(target, "|")
		domains = append(domains, name)
	}
	current, err := readCDNHosts(ctx, call, domains)
	if err != nil {
		return nil, fmt.Errorf("refresh CDN settings before deployment: %w", err)
	}
	var confirmed []string
	var problems []error
	for index, name := range domains {
		config := current[name]
		if config.Https.CertInfo.CertId == certID {
			continue
		}
		if config != previous[name] {
			problems = append(problems, fmt.Errorf("CDN domain %s changed during reconciliation", name))
			continue
		}
		confirmed = append(confirmed, targets[index])
	}
	return confirmed, errors.Join(problems...)
}

func normalizeCDNDomain(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

func cdnNameMatches(names []string, domain string) bool {
	domain = normalizeCDNDomain(domain)
	if domain == "" || strings.Contains(domain, "|") {
		return false
	}
	for _, name := range names {
		name = normalizeCDNDomain(name)
		if domain == name {
			return true
		}
		if root, wildcard := strings.CutPrefix(name, "*."); wildcard {
			label, matched := strings.CutSuffix(domain, "."+root)
			if matched && label != "" && !strings.ContainsAny(label, ".*") {
				return true
			}
		}
	}
	return false
}

func (config cdnDomainConfig) canReplaceCDNCert() bool {
	return config.Status == "online" &&
		(config.Disable == "" || config.Disable == "normal") &&
		(config.Readonly == "" || config.Readonly == "normal") &&
		config.Https.Switch == "on" &&
		(config.Https.SslStatus == "" || config.Https.SslStatus == "deployed" || config.Https.SslStatus == "failed")
}

func describeCDNConfigs(ctx context.Context, call apiCall, filter cdnDomainFilter) ([]cdnDomainConfig, error) {
	var configs []cdnDomainConfig
	for offset := 0; ; {
		var page struct {
			Domains     []cdnDomainConfig
			TotalNumber int
		}
		request := map[string]any{"Offset": offset, "Limit": cdnPageSize, "Filters": []cdnDomainFilter{filter}}
		if err := call(ctx, "cdn.DescribeDomainsConfig", request, &page); err != nil {
			return nil, fmt.Errorf("query CDN domains %v: %w", filter.Value, err)
		}
		configs = append(configs, page.Domains...)
		offset += len(page.Domains)
		if offset >= page.TotalNumber {
			return configs, nil
		}
		if len(page.Domains) == 0 {
			return nil, fmt.Errorf("CDN domain list ended at %d of %d", offset, page.TotalNumber)
		}
	}
}

func readCDNHosts(ctx context.Context, call apiCall, names []string) (map[string]cdnDomainConfig, error) {
	configs := make(map[string]cdnDomainConfig)
	for batch := range slices.Chunk(names, 5) {
		filter := cdnDomainFilter{Name: "domain", Value: batch}
		rows, err := describeCDNConfigs(ctx, call, filter)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			row.Domain = normalizeCDNDomain(row.Domain)
			if slices.Contains(batch, row.Domain) {
				configs[row.Domain] = row
			}
		}
	}
	return configs, nil
}

func describeCDNInstances(ctx context.Context, call apiCall, newID string, names []string) (map[string]cdnInstance, error) {
	instances := make(map[string]cdnInstance)
	for offset := 0; ; {
		var page struct {
			InstanceList []cdnInstance
			TotalCount   int
		}
		request := map[string]any{
			"CertificateId": newID, "Offset": offset, "Limit": cdnPageSize, "IsCache": 0,
			"Filters": []map[string]string{{"FilterKey": "domainMatch", "FilterValue": "1"}},
		}
		if err := call(ctx, "DescribeHostCdnInstanceList", request, &page); err != nil {
			return nil, fmt.Errorf("query CDN instances for certificate %q: %w", newID, err)
		}
		for _, instance := range page.InstanceList {
			if cdnNameMatches(names, instance.Domain) {
				instances[normalizeCDNDomain(instance.Domain)] = instance
			}
		}
		offset += len(page.InstanceList)
		if offset >= page.TotalCount {
			return instances, nil
		}
		if len(page.InstanceList) == 0 {
			return nil, fmt.Errorf("CDN instance list ended at %d of %d", offset, page.TotalCount)
		}
	}
}

func parseCDNCertTime(value string) time.Time {
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed
	}
	parsed, _ := time.ParseInLocation(time.DateTime, value, time.FixedZone("UTC+8", 8*60*60))
	return parsed
}

func validCDNCertDates(begin, end time.Time) bool {
	return !begin.IsZero() && end.After(begin)
}

func describeCDNCertDates(ctx context.Context, call apiCall, id string, target bool) (cdnCertDates, error) {
	var cert struct {
		CertBeginTime string
		CertEndTime   string
		Status        int
	}
	if err := call(ctx, "DescribeCertificate", map[string]any{"CertificateId": id}, &cert); err != nil {
		return cdnCertDates{}, fmt.Errorf("describe CDN certificate %q: %w", id, err)
	}
	dates := cdnCertDates{begin: parseCDNCertTime(cert.CertBeginTime), end: parseCDNCertTime(cert.CertEndTime)}
	if !validCDNCertDates(dates.begin, dates.end) {
		return cdnCertDates{}, fmt.Errorf("CDN certificate %q has invalid dates", id)
	}
	now := time.Now()
	if target && (cert.Status != 1 || now.Before(dates.begin) || !now.Before(dates.end)) {
		return cdnCertDates{}, fmt.Errorf("CDN target certificate %q is not currently usable (status %d, valid %s to %s)", id, cert.Status, dates.begin, dates.end)
	}
	return dates, nil
}

func deployCDNCertificate(ctx context.Context, call apiCall, newID string, targets []string) error {
	request := map[string]any{"CertificateId": newID, "ResourceType": "cdn", "InstanceIdList": targets, "IsCache": 0}
	var result struct {
		DeployRecordId int64
		DeployStatus   *int
	}
	if err := call(ctx, "DeployCertificateInstance", request, &result); err != nil {
		return fmt.Errorf("deploy CDN certificate %q to %v: %w", newID, targets, err)
	}
	if result.DeployRecordId <= 0 || result.DeployStatus == nil {
		return errors.New("CDN deployment response has no valid record ID or status")
	}
	if *result.DeployStatus != 0 && *result.DeployStatus != 1 {
		return fmt.Errorf("invalid CDN deployment record %d (status %d)", result.DeployRecordId, *result.DeployStatus)
	}
	id := strconv.FormatInt(result.DeployRecordId, 10)
	ctx, cancel := context.WithTimeout(ctx, cdnDeployWait)
	defer cancel()
	domains := make([]string, 0, len(targets))
	billingByDomain := make(map[string]string, len(targets))
	for _, target := range targets {
		name, billing, _ := strings.Cut(target, "|")
		domains = append(domains, name)
		billingByDomain[name] = billing
	}
	ticker := time.NewTicker(cdnPollInterval)
	defer ticker.Stop()
	recordsDone := false
	for {
		if !recordsDone {
			var err error
			recordsDone, err = checkCDNDeployRecord(ctx, call, newID, id, domains)
			if err != nil {
				return err
			}
		}
		if recordsDone {
			configs, err := readCDNHosts(ctx, call, domains)
			if err != nil {
				return fmt.Errorf("verify CDN deployment record %s: %w", id, err)
			}
			verified := true
			for _, name := range domains {
				config := configs[name]
				if config.Https.Switch != "on" || config.Https.CertInfo.CertId != newID ||
					(config.Https.SslStatus != "" && config.Https.SslStatus != "deployed") {
					verified = false
					continue
				}
				if config.HttpsBilling.Switch != "" {
					billing, err := cdnBillingSwitch(config, cdnInstance{})
					if err != nil || billing != billingByDomain[name] {
						return fmt.Errorf("CDN deployment record %s changed HTTPS billing for %s from %q to %q", id, name, billingByDomain[name], config.HttpsBilling.Switch)
					}
				}
			}
			if verified {
				log.Printf("CDN deployment record %s verified certificate %q for %v", id, newID, domains)
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("verify CDN deployment record %s for certificate %q: %w", id, newID, ctx.Err())
		case <-ticker.C:
		}
	}
}

func checkCDNDeployRecord(ctx context.Context, call apiCall, certID, recordID string, domains []string) (bool, error) {
	var running bool
	confirmed := make(map[string]bool, len(domains))
	for offset := 0; ; {
		var page struct {
			TotalCount             int
			RunningTotalCount      int
			PendingTotalCount      int
			DeployRecordDetailList []struct {
				CertId   string
				Domains  []string
				Status   *int
				ErrorMsg string
			}
		}
		request := map[string]any{"DeployRecordId": recordID, "Offset": offset, "Limit": cdnPageSize}
		if err := call(ctx, "DescribeHostDeployRecordDetail", request, &page); err != nil {
			return false, fmt.Errorf("query CDN deployment record %s: %w", recordID, err)
		}
		running = running || page.RunningTotalCount > 0 || page.PendingTotalCount > 0
		for _, row := range page.DeployRecordDetailList {
			if row.CertId != certID {
				continue
			}
			for _, domain := range row.Domains {
				name, _, _ := strings.Cut(domain, "|")
				name = normalizeCDNDomain(name)
				if !slices.Contains(domains, name) {
					continue
				}
				if row.Status == nil {
					return false, fmt.Errorf("CDN deployment record %s for %s has no status", recordID, name)
				}
				switch *row.Status {
				case 0, 3:
					running = true
				case 1:
					confirmed[name] = true
				default:
					return false, fmt.Errorf("CDN deployment record %s for %s returned status %d (%s)", recordID, name, *row.Status, row.ErrorMsg)
				}
			}
		}
		offset += len(page.DeployRecordDetailList)
		if offset >= page.TotalCount {
			if page.TotalCount == 0 && offset == 0 {
				return false, nil
			}
			break
		}
		if len(page.DeployRecordDetailList) == 0 {
			return false, fmt.Errorf("CDN deployment record %s ended at %d of %d", recordID, offset, page.TotalCount)
		}
	}
	if running {
		return false, nil
	}
	if len(confirmed) != len(domains) {
		var missing []string
		for _, name := range domains {
			if !confirmed[name] {
				missing = append(missing, name)
			}
		}
		return false, fmt.Errorf("CDN deployment record %s has no successful entry for certificate %q and domains %v", recordID, certID, missing)
	}
	return true, nil
}
