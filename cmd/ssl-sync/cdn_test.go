package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestCDNNameMatches(t *testing.T) {
	for _, test := range []struct {
		domain string
		want   bool
	}{
		{"cdn.aoe.top", true}, {"CDN.AOE.TOP.", true}, {"*.aoe.top", true},
		{"aoe.top", false}, {"a.b.aoe.top", false}, {"aoe.top.example.com", false},
		{"cdn.notaoe.top", false}, {"cdn|on.aoe.top", false},
		{"glossmod.com", true}, {"cdn.glossmod.com", true},
	} {
		t.Run(test.domain, func(t *testing.T) {
			if got := cdnNameMatches([]string{"*.aoe.top", "glossmod.com", "*.glossmod.com"}, test.domain); got != test.want {
				t.Errorf("matches = %v, want %v", got, test.want)
			}
		})
	}
}

func TestReconcileCDN(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		older := newCDNTestConfig("amm.aoe.top", "prior", "on", now.Add(-5*time.Minute), now.Add(30*time.Minute))
		older.HttpsBilling.Switch = "off"
		sslOnly := newCDNTestConfig("lk.aoe.top", "prior", "on", now.Add(-10*time.Minute), now.Add(30*time.Minute))
		current := newCDNTestConfig("current.aoe.top", "newID", "on", now.Add(-time.Hour), now.Add(time.Hour))
		newer := newCDNTestConfig("newer.aoe.top", "newerID", "on", now.Add(-48*time.Hour), now.Add(-24*time.Hour))
		longer := newCDNTestConfig("longer.aoe.top", "longerID", "on", now.Add(-48*time.Hour), now.Add(-24*time.Hour))
		httpOnly := newCDNTestConfig("http.aoe.top", "", "off", time.Time{}, time.Time{})
		offline := newCDNTestConfig("offline.aoe.top", "prior", "on", time.Time{}, time.Time{})
		offline.Status = "offline"
		processing := newCDNTestConfig("processing.aoe.top", "prior", "on", time.Time{}, time.Time{})
		processing.Https.SslStatus = "deploying"
		changed := newCDNTestConfig("changed.aoe.top", "prior", "on", now.Add(-48*time.Hour), now.Add(-24*time.Hour))
		changed.HttpsBilling.Switch = "on"
		unrelated := newCDNTestConfig("aoe.top.example.com", "prior", "on", time.Time{}, time.Time{})
		tooDeep := newCDNTestConfig("deep.cdn.aoe.top", "prior", "on", time.Time{}, time.Time{})
		wrongApex := newCDNTestConfig("aoe.top", "prior", "on", time.Time{}, time.Time{})
		var deployCalls, taskCalls, configReads, staleChecks int
		call := func(_ context.Context, action string, input, output any) error {
			params := input.(map[string]any)
			switch action {
			case "cdn.DescribeDomainsConfig":
				filter := params["Filters"].([]cdnDomainFilter)[0]
				if filter.Name != "domain" {
					t.Fatalf("unexpected filter %v", filter)
				}
				if filter.Fuzzy {
					if !slices.Equal(filter.Value, []string{"aoe.top"}) {
						t.Fatalf("unexpected fuzzy filter %v", filter)
					}
					if params["Offset"] == 0 {
						return cdnTestResponse(output, map[string]any{"TotalNumber": 11, "Domains": []cdnDomainConfig{older, current, newer, longer, httpOnly}})
					}
					if params["Offset"] != 5 {
						t.Fatalf("unexpected CDN offset %v", params["Offset"])
					}
					return cdnTestResponse(output, map[string]any{"TotalNumber": 11, "Domains": []cdnDomainConfig{older, offline, changed, unrelated, tooDeep, wrongApex}})
				}
				var found []cdnDomainConfig
				for _, name := range filter.Value {
					switch name {
					case sslOnly.Domain:
						found = append(found, sslOnly)
					case older.Domain:
						found = append(found, older)
					case changed.Domain:
						revised := changed
						revised.Https.CertInfo = newer.Https.CertInfo
						found = append(found, revised)
					case processing.Domain:
						found = append(found, processing)
					default:
						t.Fatalf("unexpected exact lookup %q", name)
					}
				}
				if deployCalls > 0 {
					configReads++
					if configReads > 1 {
						for i := range found {
							found[i].Https.CertInfo.CertId = "newID"
						}
					}
				}
				return cdnTestResponse(output, map[string]any{"TotalNumber": len(found), "Domains": found})
			case "DescribeCertificate":
				switch params["CertificateId"] {
				case "newID":
					return cdnTestCertResponse(output, 1, now.Add(-time.Hour), now.Add(time.Hour))
				case "newerID":
					return cdnTestCertResponse(output, 1, now.Add(-time.Minute), now.Add(30*time.Minute))
				case "longerID":
					return cdnTestCertResponse(output, 1, now.Add(-24*time.Hour), now.Add(48*time.Hour))
				case "prior":
					staleChecks++
					return cdnTestCertResponse(output, 1, now.Add(-48*time.Hour), now.Add(30*time.Minute))
				default:
					t.Fatalf("unexpected cert lookup %v", params)
				}
			case "DescribeHostCdnInstanceList":
				if params["CertificateId"] != "newID" || params["OldCertificateId"] != nil || params["IsCache"] != 0 {
					t.Fatalf("SSL CDN inventory unexpectedly constrained %v", params)
				}
				switch params["Offset"] {
				case 0:
					return cdnTestResponse(output, map[string]any{"TotalCount": 3, "InstanceList": []cdnInstance{{Domain: sslOnly.Domain, Status: "online", HttpsBillingSwitch: "1"}}})
				case 1:
					return cdnTestResponse(output, map[string]any{"TotalCount": 3, "InstanceList": []cdnInstance{{Domain: sslOnly.Domain, Status: "online", HttpsBillingSwitch: "1"}, {Domain: processing.Domain, Status: "online"}}})
				default:
					t.Fatalf("unexpected SSL offset %v", params)
				}
			case "DeployCertificateInstance":
				deployCalls++
				want := []string{"amm.aoe.top|off", "lk.aoe.top|on"}
				if params["CertificateId"] != "newID" || params["ResourceType"] != "cdn" || !slices.Equal(params["InstanceIdList"].([]string), want) {
					t.Fatalf("unexpected deployment %v, want %v", params, want)
				}
				return cdnTestResponse(output, map[string]any{"DeployRecordId": 42, "DeployStatus": 1})
			case "DescribeHostDeployRecordDetail":
				if params["DeployRecordId"] != "42" {
					t.Fatalf("unexpected deployment record %v", params)
				}
				taskCalls++
				status := 1
				if taskCalls == 1 {
					status = 3
				}
				if params["Offset"] == 0 {
					return cdnTestRecordResponse(output, 2, "newID", status, "amm.aoe.top|off")
				}
				return cdnTestRecordResponse(output, 2, "newID", 1, "lk.aoe.top|on")
			}
			return fmt.Errorf("unexpected action %s", action)
		}
		err := reconcileCDN(t.Context(), call, []string{"*.aoe.top"}, "newID", true)
		if err == nil || !strings.Contains(err.Error(), "changed.aoe.top changed during reconciliation") {
			t.Fatalf("got %v, want changed settings error", err)
		}
		if deployCalls != 1 || staleChecks != 1 || taskCalls != 4 || configReads != 2 {
			t.Fatalf("deployment calls = %d, task reads = %d, config verifications = %d, old cert reads = %d", deployCalls, taskCalls, configReads, staleChecks)
		}
	})
}

func TestReconcileCDNDryRunWithoutCertificateID(t *testing.T) {
	ctx := t.Context()
	calls := 0
	call := func(_ context.Context, action string, input, output any) error {
		calls++
		if action != "cdn.DescribeDomainsConfig" {
			t.Fatalf("dry run with no ID unexpectedly invoked %s", action)
		}
		filters := input.(map[string]any)["Filters"].([]cdnDomainFilter)
		if len(filters) != 1 || !slices.Equal(filters[0].Value, []string{"glossmod.com"}) || !filters[0].Fuzzy {
			t.Fatalf("unexpected filters %v", filters)
		}
		return cdnTestResponse(output, map[string]any{"TotalNumber": 2, "Domains": []cdnDomainConfig{
			newCDNTestConfig("glossmod.com", "old", "on", time.Time{}, time.Time{}),
			newCDNTestConfig("no-https.glossmod.com", "", "off", time.Time{}, time.Time{}),
		}})
	}
	if err := reconcileCDN(ctx, call, []string{"*.glossmod.com", "glossmod.com"}, "", false); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("inventory calls = %d, want 1", calls)
	}
}

func TestCDNRejectsBadDeploymentResults(t *testing.T) {
	for _, test := range []struct {
		name   string
		cert   string
		status int
		domain string
		want   string
	}{
		{"another certificate", "unrelated", 1, "cdn.aoe.top|on", "no successful entry"},
		{"another domain", "target", 1, "different.aoe.top|on", "no successful entry"},
		{"deployment failed", "target", 2, "cdn.aoe.top|on", "status 2"},
		{"deployment rolled back", "target", 4, "cdn.aoe.top|on", "status 4"},
	} {
		t.Run(test.name, func(t *testing.T) {
			call := func(_ context.Context, action string, input, output any) error {
				if action != "DescribeHostDeployRecordDetail" {
					t.Fatalf("unexpected call %s", action)
				}
				return cdnTestRecordResponse(output, 1, test.cert, test.status, test.domain)
			}
			done, err := checkCDNDeployRecord(t.Context(), call, "target", "42", []string{"cdn.aoe.top"})
			if done || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("done = %v, err = %v, want %q", done, err, test.want)
			}
		})
	}
}

func TestCDNRejectsInvalidTargetCertificate(t *testing.T) {
	now := time.Now()
	for _, test := range []struct {
		name   string
		status int
		begin  time.Time
		end    time.Time
	}{
		{"revoked", 10, now.Add(-time.Hour), now.Add(time.Hour)},
		{"expired", 3, now.Add(-2 * time.Hour), now.Add(-time.Hour)},
		{"expired with stale status", 1, now.Add(-2 * time.Hour), now.Add(-time.Hour)},
		{"not active yet", 1, now.Add(time.Hour), now.Add(2 * time.Hour)},
	} {
		t.Run(test.name, func(t *testing.T) {
			call := func(_ context.Context, action string, input, output any) error {
				if action != "DescribeCertificate" {
					t.Fatalf("unexpected call %s", action)
				}
				return cdnTestCertResponse(output, test.status, test.begin, test.end)
			}
			if _, err := describeCDNCertDates(t.Context(), call, "target", true); err == nil {
				t.Fatal("accepted unusable certificate")
			}
		})
	}
}

func TestCDNChecksExpiryForUntrackedCurrentCertificate(t *testing.T) {
	now := time.Now()
	target := cdnCertDates{begin: now.Add(-time.Hour), end: now.Add(time.Hour)}
	call := func(_ context.Context, action string, input, output any) error {
		t.Fatalf("unexpected lookup %s without a current certificate ID", action)
		return nil
	}
	current := cdnCertificate{ExpireTime: now.Add(-2 * time.Hour).Format(time.RFC3339)}
	replace, err := checkCDNCertReplacement(t.Context(), call, "cdn.aoe.top", current, "target", target, nil)
	if !replace || err != nil {
		t.Fatalf("replace = %v, err = %v for non-overlapping certificate", replace, err)
	}
	current.ExpireTime = now.Add(-time.Minute).Format(time.RFC3339)
	current.DeployTime = now.Add(-2 * time.Hour).Format(time.RFC3339)
	replace, err = checkCDNCertReplacement(t.Context(), call, "cdn.aoe.top", current, "target", target, nil)
	if replace || err == nil || !strings.Contains(err.Error(), "unknown current certificate validity") {
		t.Fatalf("replace = %v, err = %v", replace, err)
	}
}

func TestCDNUsesPublicCertificateForUntrackedBinding(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	leaf, intermediate, _, _ := newSyncTestChain(t, now, []string{"cdn.aoe.top"}, nil)
	current := cdnCertificate{
		Certificate: string(leaf) + string(intermediate),
		DeployTime:  now.Add(-time.Minute).Format(time.RFC3339),
		ExpireTime:  now.Add(-48 * time.Hour).Format(time.RFC3339),
	}
	call := func(_ context.Context, action string, input, output any) error {
		t.Fatalf("unexpected lookup %s without a current certificate ID", action)
		return nil
	}
	for _, tc := range []struct {
		name   string
		target cdnCertDates
		want   bool
	}{
		{"PEM dates permit rotation", cdnCertDates{now.Add(-30 * time.Minute), now.Add(48 * time.Hour)}, true},
		{"PEM expiry blocks downgrade", cdnCertDates{now.Add(-30 * time.Minute), now.Add(2 * time.Hour)}, false},
		{"PEM start blocks downgrade", cdnCertDates{now.Add(-2 * time.Hour), now.Add(48 * time.Hour)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replace, err := checkCDNCertReplacement(t.Context(), call, "cdn.aoe.top", current, "target", tc.target, nil)
			if replace != tc.want || err != nil {
				t.Fatalf("replace = %v, err = %v, want %v", replace, err, tc.want)
			}
		})
	}
	current.Certificate = "unparseable"
	if replace, err := checkCDNCertReplacement(t.Context(), call, "cdn.aoe.top", current, "target", cdnCertDates{now, now.Add(48 * time.Hour)}, nil); replace || err == nil {
		t.Fatalf("malformed PEM with conflicting metadata: replace = %v, err = %v", replace, err)
	}
}

func TestCDNCertificateLookupFailureKeepsManagedCertificate(t *testing.T) {
	now := time.Now()
	current := cdnCertificate{
		CertId:     "unavailable",
		DeployTime: now.Add(-48 * time.Hour).Format(time.RFC3339),
		ExpireTime: now.Add(-24 * time.Hour).Format(time.RFC3339),
	}
	calls := 0
	call := func(_ context.Context, action string, input, output any) error {
		calls++
		if action != "DescribeCertificate" || input.(map[string]any)["CertificateId"] != "unavailable" {
			t.Fatalf("unexpected certificate lookup %s %v", action, input)
		}
		return fmt.Errorf("certificate unavailable")
	}
	validities := make(map[string]cdnCertLookup)
	for _, domain := range []string{"amm.aoe.top", "lk.aoe.top"} {
		replace, err := checkCDNCertReplacement(t.Context(), call, domain, current, "target", cdnCertDates{now.Add(-time.Hour), now.Add(time.Hour)}, validities)
		if replace || err == nil || !strings.Contains(err.Error(), "certificate unavailable") {
			t.Fatalf("replace = %v, err = %v for %s", replace, err, domain)
		}
	}
	if calls != 1 {
		t.Fatalf("certificate read attempts = %d, want 1", calls)
	}
}

func TestCDNDeploymentKeepsHTTPSBillingSwitch(t *testing.T) {
	call := func(_ context.Context, action string, input, output any) error {
		switch action {
		case "DeployCertificateInstance":
			return cdnTestResponse(output, map[string]any{"DeployRecordId": 42, "DeployStatus": 0})
		case "DescribeHostDeployRecordDetail":
			return cdnTestRecordResponse(output, 1, "target", 1, "cdn.aoe.top|off")
		case "cdn.DescribeDomainsConfig":
			config := newCDNTestConfig("cdn.aoe.top", "target", "on", time.Time{}, time.Time{})
			config.HttpsBilling.Switch = "on"
			return cdnTestResponse(output, map[string]any{"TotalNumber": 1, "Domains": []cdnDomainConfig{config}})
		}
		return fmt.Errorf("unexpected action %s", action)
	}
	err := deployCDNCertificate(t.Context(), call, "target", []string{"cdn.aoe.top|off"})
	if err == nil || !strings.Contains(err.Error(), "changed HTTPS billing") {
		t.Fatalf("got %v, want billing change error", err)
	}
}

func TestCDNRequiresKnownHttpsBilling(t *testing.T) {
	config := cdnDomainConfig{Domain: "cdn.aoe.top"}
	if _, err := cdnBillingSwitch(config, cdnInstance{}); err == nil {
		t.Fatal("accepted an unknown HTTPS billing switch")
	}
}

func newCDNTestConfig(domain, id, https string, begin, end time.Time) cdnDomainConfig {
	config := cdnDomainConfig{Domain: domain, Status: "online"}
	config.Https.Switch = https
	config.Https.SslStatus = "deployed"
	config.Https.CertInfo.CertId = id
	if !begin.IsZero() {
		config.Https.CertInfo.DeployTime = begin.Format(time.RFC3339)
		config.Https.CertInfo.ExpireTime = end.Format(time.RFC3339)
	}
	return config
}

func cdnTestResponse(output, response any) error {
	body, err := json.Marshal(response)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, output)
}

func cdnTestCertResponse(output any, status int, start, end time.Time) error {
	return cdnTestResponse(output, map[string]any{"Status": status, "CertBeginTime": start.Format(time.RFC3339), "CertEndTime": end.Format(time.RFC3339)})
}

func cdnTestRecordResponse(output any, count int, cert string, status int, domain string) error {
	return cdnTestResponse(output, map[string]any{
		"TotalCount": count,
		"DeployRecordDetailList": []map[string]any{
			{"CertId": cert, "Status": status, "Domains": []string{domain}},
		},
	})
}
