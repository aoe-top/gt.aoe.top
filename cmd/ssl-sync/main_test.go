package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseSyncSiteAndCDNScope(t *testing.T) {
	for _, tc := range []struct {
		site  string
		names []string
	}{
		{"aoe.top", []string{"*.aoe.top"}},
		{"glossmod.com", []string{"*.glossmod.com", "glossmod.com"}},
		{"gg.aoe.top", nil},
	} {
		t.Run(tc.site, func(t *testing.T) {
			config, err := parseSyncConfig([]string{"-site", tc.site, "-cert", "fullchain.pem", "-key", "key.pem"}, io.Discard)
			if tc.names == nil {
				if err == nil {
					t.Fatal("unknown site was accepted")
				}
				return
			}
			if err != nil || config.apply || config.certPath != "fullchain.pem" || config.keyPath != "key.pem" || !slices.Equal(config.cdnNames, tc.names) {
				t.Fatalf("parse flags = %+v, %v", config, err)
			}
		})
	}
}

func TestValidateLocalCertificate(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		name, site, wantErr string
		names               []string
		ips                 []net.IP
		change              func(cert, intermediate, key []byte, roots *x509.CertPool) ([]byte, []byte, *x509.CertPool, time.Time)
	}{
		{name: "aoe wildcard", site: "aoe.top", names: []string{"*.aoe.top"}},
		{name: "aoe wildcard and apex", site: "aoe.top", names: []string{"*.aoe.top", "aoe.top"}},
		{name: "glossmod wildcard and apex", site: "glossmod.com", names: []string{"*.glossmod.com", "glossmod.com"}},
		{name: "glossmod missing apex", site: "glossmod.com", names: []string{"*.glossmod.com"}, wantErr: "do not meet the policy"},
		{name: "other domain", site: "aoe.top", names: []string{"*.aoe.top", "example.com"}, wantErr: "outside the aoe.top certificate policy"},
		{name: "extra DNS SAN in the same site", site: "aoe.top", names: []string{"*.aoe.top", "api.aoe.top"}, wantErr: "outside the aoe.top certificate policy"},
		{name: "IP SAN", site: "aoe.top", names: []string{"*.aoe.top"}, ips: []net.IP{net.IPv4(127, 0, 0, 1)}, wantErr: "must contain only DNS names"},
		{name: "expired", site: "aoe.top", names: []string{"*.aoe.top"}, wantErr: "not currently valid", change: func(cert, intermediate, key []byte, roots *x509.CertPool) ([]byte, []byte, *x509.CertPool, time.Time) {
			return append(cert, intermediate...), key, roots, now.Add(48 * time.Hour)
		}},
		{name: "not yet valid", site: "aoe.top", names: []string{"*.aoe.top"}, wantErr: "not currently valid", change: func(cert, intermediate, key []byte, roots *x509.CertPool) ([]byte, []byte, *x509.CertPool, time.Time) {
			return append(cert, intermediate...), key, roots, now.Add(-48 * time.Hour)
		}},
		{name: "missing intermediate", site: "aoe.top", names: []string{"*.aoe.top"}, wantErr: "must include the leaf and its intermediate", change: func(cert, intermediate, key []byte, roots *x509.CertPool) ([]byte, []byte, *x509.CertPool, time.Time) {
			return cert, key, roots, now
		}},
		{name: "wrong order", site: "aoe.top", names: []string{"*.aoe.top"}, wantErr: "not currently valid", change: func(cert, intermediate, key []byte, roots *x509.CertPool) ([]byte, []byte, *x509.CertPool, time.Time) {
			return append(intermediate, cert...), key, roots, now
		}},
		{name: "untrusted CA", site: "aoe.top", names: []string{"*.aoe.top"}, wantErr: "verify certificate against trusted roots", change: func(cert, intermediate, key []byte, roots *x509.CertPool) ([]byte, []byte, *x509.CertPool, time.Time) {
			return append(cert, intermediate...), key, x509.NewCertPool(), now
		}},
		{name: "mismatched key", site: "aoe.top", names: []string{"*.aoe.top"}, wantErr: "private key does not match public key", change: func(cert, intermediate, key []byte, roots *x509.CertPool) ([]byte, []byte, *x509.CertPool, time.Time) {
			_, _, wrongKey, _ := newSyncTestChain(t, now, []string{"*.aoe.top"}, nil)
			return append(cert, intermediate...), wrongKey, roots, now
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cert, intermediate, key, roots := newSyncTestChain(t, now, tc.names, tc.ips)
			chain, at := append(cert, intermediate...), now
			if tc.change != nil {
				chain, key, roots, at = tc.change(cert, intermediate, key, roots)
			}
			validated, err := validateLocalCertificate(tc.site, chain, key, roots, at)
			if tc.wantErr == "" {
				if err != nil || !slices.Equal(validated.leaf.DNSNames, tc.names) {
					t.Fatalf("validate certificate error = %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("validate certificate error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func newSyncTestChain(t *testing.T, now time.Time, names []string, ips []net.IP) ([]byte, []byte, []byte, *x509.CertPool) {
	t.Helper()
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test root"},
		NotBefore: now.Add(-7 * 24 * time.Hour), NotAfter: now.Add(7 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	intermediate := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "test intermediate"},
		NotBefore: root.NotBefore, NotAfter: root.NotAfter,
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: names[0]},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour), DNSNames: names, IPAddresses: ips,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	rootCert, rootKey := signSyncTestCertificate(t, root, root, nil)
	intermediateCert, intermediateKey := signSyncTestCertificate(t, intermediate, rootCert, rootKey)
	leafCert, leafKey := signSyncTestCertificate(t, leaf, intermediateCert, intermediateKey)
	key, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(rootCert)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafCert.Raw}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: intermediateCert.Raw}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), roots
}

func signSyncTestCertificate(t *testing.T, template, parent *x509.Certificate, parentKey ed25519.PrivateKey) (*x509.Certificate, ed25519.PrivateKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if parentKey == nil {
		parentKey = privateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, publicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, privateKey
}

func TestFindOrUploadCertificate(t *testing.T) {
	for _, tc := range []struct {
		name, lookup, upload, want string
		apply                      bool
	}{
		{"dry run absent", `{"RepeatCertId":null}`, "", "", false},
		{"dry run absent field", `{"RequestId":"request"}`, "", "", false},
		{"apply reuses", `{"RepeatCertId":"old-cert"}`, "", "old-cert", true},
		{"apply uploads", `{"RepeatCertId":""}`, `{"CertificateId":"new-cert","RepeatCertId":null}`, "new-cert", true},
		{"apply handles concurrent upload", `{"RepeatCertId":null}`, `{"CertificateId":"","RepeatCertId":"other-cert"}`, "other-cert", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []deploymentAPIStep{{"CheckCertificateExist", `{"CertificatePublicKey":"test chain"}`, tc.lookup}}
			if tc.upload != "" {
				steps = append(steps, deploymentAPIStep{"UploadCertificate", `{"CertificatePublicKey":"test chain","CertificatePrivateKey":"test key","CertificateType":"SVR","Repeatable":false}`, tc.upload})
			}
			cert, err := findOrUploadCertificate(t.Context(), deploymentAPI(t, steps...), syncConfig{apply: tc.apply}, localCertificate{chainPEM: "test chain", keyPEM: "test key"})
			if err != nil || cert != tc.want {
				t.Fatalf("certificate = %q, %v, want %q", cert, err, tc.want)
			}
		})
	}
}

func TestFindOrUploadCertificateRechecksAfterUploadError(t *testing.T) {
	var lookups int
	call := func(ctx context.Context, action string, request, output any) error {
		switch action {
		case "CheckCertificateExist":
			lookups++
			if lookups == 1 {
				return json.Unmarshal([]byte(`{"RepeatCertId":null}`), output)
			}
			return json.Unmarshal([]byte(`{"RepeatCertId":"uploaded-concurrently"}`), output)
		case "UploadCertificate":
			return errors.New("FailedOperation.CertificateExists")
		default:
			t.Fatalf("unexpected call %s", action)
			return nil
		}
	}
	certID, err := findOrUploadCertificate(t.Context(), call, syncConfig{apply: true}, localCertificate{chainPEM: "test chain", keyPEM: "test key"})
	if err != nil || certID != "uploaded-concurrently" || lookups != 2 {
		t.Fatalf("certificate = %q, %v, lookups = %d", certID, err, lookups)
	}
}

func TestListCloudCertificatesPaginatesWithFullSANs(t *testing.T) {
	call := deploymentAPI(t,
		deploymentAPIStep{"DescribeCertificates", `{"Limit":1000,"Offset":0,"CertificateType":"SVR"}`, `{"TotalCount":2,"Certificates":[{"CertificateId":"first","Domain":"aoe.top","CertSANs":["*.aoe.top","aoe.top","other.test"]}]}`},
		deploymentAPIStep{"DescribeCertificates", `{"Limit":1000,"Offset":1,"CertificateType":"SVR"}`, `{"TotalCount":2,"Certificates":[{"CertificateId":"second","SubjectAltName":["*.glossmod.com","glossmod.com"]}]}`},
	)
	certs, err := listCloudCertificates(t.Context(), call)
	if err != nil || len(certs) != 2 || !slices.Equal(certs[0].CertSANs, []string{"*.aoe.top", "aoe.top", "other.test"}) || !slices.Equal(certs[1].SubjectAltName, []string{"*.glossmod.com", "glossmod.com"}) {
		t.Fatalf("list certificates = %+v, %v", certs, err)
	}
}

func TestReconcileOldCertificateKeepsUncoveredOrNewerCertificates(t *testing.T) {
	for _, tc := range []struct {
		name, domain, certSANs, details string
		wantsDiscovery                  bool
	}{
		{"old wildcard", "*.aoe.top", `["*.aoe.top"]`, `{"SubjectAltName":["*.aoe.top"],"CertBeginTime":"2026-10-01 00:00:00","CertEndTime":"2026-12-30 00:00:00"}`, true},
		{"old leaf covered by wildcard", "www.aoe.top", `["www.aoe.top"]`, `{"SubjectAltName":["www.aoe.top"],"CertBeginTime":"2026-10-01 00:00:00","CertEndTime":"2026-12-30 00:00:00"}`, true},
		{"old apex", "aoe.top", `[]`, `{"SubjectAltName":["aoe.top"],"CertBeginTime":"2026-10-01 00:00:00","CertEndTime":"2026-12-30 00:00:00"}`, true},
		{"foreign SAN buried in inventory", "*.aoe.top", `["*.aoe.top","foreign.test"]`, `{"SubjectAltName":["*.aoe.top"]}`, false},
		{"foreign SAN in detail", "*.aoe.top", `["*.aoe.top"]`, `{"SubjectAltName":["*.aoe.top","foreign.test"]}`, false},
		{"nested domain", "foo.bar.aoe.top", `[]`, `{"SubjectAltName":["foo.bar.aoe.top"]}`, false},
		{"newer expiration", "*.aoe.top", `[]`, `{"SubjectAltName":["*.aoe.top"],"CertBeginTime":"2026-10-01 00:00:00","CertEndTime":"2027-03-30 00:00:00"}`, false},
		{"newer issuance", "*.aoe.top", `[]`, `{"SubjectAltName":["*.aoe.top"],"CertBeginTime":"2026-12-31 00:00:00","CertEndTime":"2027-01-30 00:00:00"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			leaf := &x509.Certificate{DNSNames: []string{"*.aoe.top", "aoe.top"}, NotBefore: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)}
			old := cloudCertificate{CertificateId: "old-cert", Domain: tc.domain}
			if err := json.Unmarshal([]byte(tc.certSANs), &old.CertSANs); err != nil {
				t.Fatal(err)
			}
			steps := []deploymentAPIStep{{"DescribeCertificate", `{"CertificateId":"old-cert"}`, `{"CertificateId":"old-cert",` + strings.TrimPrefix(tc.details, "{")}}
			if tc.wantsDiscovery {
				steps = append(steps, bindingAPISteps("task", `[]`, `{"Status":1}`)...)
			}
			if err := reconcileOldCertificate(t.Context(), deploymentAPI(t, steps...), false, leaf, "new-cert", old); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReconcileOldCertificatesContinuesAfterIndependentFailures(t *testing.T) {
	lookupFailure := errors.New("temporary old certificate lookup failure")
	var actions []string
	call := func(ctx context.Context, action string, request, output any) error {
		actions = append(actions, action)
		var response string
		switch action {
		case "DescribeCertificates":
			response = `{"TotalCount":2,"Certificates":[{"CertificateId":"bad","Domain":"*.aoe.top","Status":1},{"CertificateId":"old-cert","Domain":"*.aoe.top","Status":1}]}`
		case "DescribeCertificate":
			if request.(map[string]string)["CertificateId"] == "bad" {
				return lookupFailure
			}
			response = `{"CertificateId":"old-cert","SubjectAltName":["*.aoe.top"],"CertBeginTime":"2026-10-01 00:00:00","CertEndTime":"2026-12-30 00:00:00"}`
		case "CreateCertificateBindResourceSyncTask":
			response = `{"CertTaskIds":[{"CertId":"old-cert","TaskId":"task"}]}`
		case "DescribeCertificateBindResourceTaskResult":
			response = `{"SyncTaskBindResourceResult":[{"TaskId":"task","Status":1,"BindResourceResult":[]}]}`
		case "DescribeCertificateBindResourceTaskDetail":
			response = `{"Status":1}`
		default:
			return fmt.Errorf("unexpected request %s", action)
		}
		return json.Unmarshal([]byte(response), output)
	}
	leaf := &x509.Certificate{DNSNames: []string{"*.aoe.top"}, NotBefore: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)}
	err := reconcileOldCertificates(t.Context(), call, syncConfig{site: "aoe.top"}, leaf, "new-cert")
	if !errors.Is(err, lookupFailure) || !slices.Contains(actions, "DescribeCertificateBindResourceTaskDetail") {
		t.Fatalf("error = %v, calls = %v", err, actions)
	}
}
