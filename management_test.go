package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestManagementBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, token, auth, origin string
		want                      int
	}{
		{"disabled", "", "", "", 404},
		{"missing token", "secret", "", "", 401},
		{"wrong token", "secret", "Bearer nope", "", 401},
		{"origin rejected", "secret", "Bearer secret", "https://example.com", 403},
		{"null origin rejected", "secret", "Bearer secret", "null", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", strings.NewReader(`{}`))
			r.Header.Set("Authorization", tc.auth)
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			managementHandler(nil, tc.token).ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status=%d want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestManagementMCPInitializeAndList(t *testing.T) {
	h := managementHandler(nil, "secret")
	for _, body := range []string{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`} {
		r := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer secret")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), `"error"`) {
			t.Fatalf("MCP response: %d %s", w.Code, w.Body.String())
		}
		if strings.Contains(body, "tools/list") && !strings.Contains(w.Body.String(), "upload_asset") {
			t.Fatal("upload tool missing")
		}
	}
}

func TestValidateUpload(t *testing.T) {
	for _, tc := range []struct {
		name, filename string
		data           []byte
		ok             bool
	}{
		{"binary", "app.bin", []byte{0, 1, 2, 3}, true},
		{"html", "page.html", []byte("<!DOCTYPE html><html></html>"), false},
		{"svg", "cover.svg", []byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"), false},
		{"traversal", "../a.zip", []byte{0, 1}, false},
		{"empty", "a.zip", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := validateUpload(uploadInput{Filename: tc.filename, Data: base64.StdEncoding.EncodeToString(tc.data)})
			if (err == nil) != tc.ok {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestValidateWork(t *testing.T) {
	if validateWork(WorkContent{}) == nil {
		t.Fatal("empty work accepted")
	}
	c := WorkContent{Title: "Title", Category: "game", Summary: "Summary", Description: "Description", Cover: "https://example.com/a.png"}
	if err := validateWork(c); err != nil {
		t.Fatal(err)
	}
	c.Description = strings.Repeat("a", 256<<10)
	if validateWork(c) == nil {
		t.Fatal("oversized work accepted")
	}
}

func TestManagementLifecycleIntegration(t *testing.T) {
	db := testDatabase(t)
	h := managementHandler(db, "secret")
	call := func(name string, args any, wantError bool) map[string]any {
		t.Helper()
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var reply struct {
			Result struct {
				IsError    bool           `json:"isError"`
				Structured map[string]any `json:"structuredContent"`
			} `json:"result"`
			Error any `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || reply.Error != nil || reply.Result.IsError != wantError {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
		if !wantError && reply.Result.Structured == nil {
			t.Fatalf("%s: structured object missing", name)
		}
		return reply.Result.Structured
	}
	image := call("upload_asset", uploadInput{Filename: "cover.png", Data: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/lN8AAAAASUVORK5CYII="}, false)
	file := call("upload_asset", uploadInput{Filename: "app.bin", Data: base64.StdEncoding.EncodeToString([]byte{0, 1, 2, 3})}, false)
	mediaSite := &site{db: db, logger: slog.Default()}
	checkAsset := func(asset map[string]any, status int, disposition string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, asset["url"].(string), nil)
		req.SetPathValue("id", asset["id"].(string))
		w := httptest.NewRecorder()
		mediaSite.asset(w, req)
		if w.Code != status || !strings.HasPrefix(w.Header().Get("Content-Disposition"), disposition) {
			t.Fatalf("media id %s: got HTTP %d %q, want %d %q", asset["id"], w.Code, w.Header().Get("Content-Disposition"), status, disposition)
		}
		if status == 200 && w.Body.Len() != int(asset["sizeBytes"].(float64)) {
			t.Fatalf("wrong asset length: %d", w.Body.Len())
		}
	}
	checkAsset(image, 404, "")
	checkAsset(file, 404, "")
	profile := SiteProfile{HeroDescription: "Build and create", AuthorName: "Tester", AuthorBio: "Independent creator", HeroImage: image["url"].(string), AuthorAvatar: "/images/author.jpg"}
	call("save_site_profile", profile, false)
	checkAsset(image, 200, "inline")
	gotProfile := call("get_site_profile", emptyInput{}, false)
	if gotProfile["authorName"] != "Tester" || gotProfile["heroImage"] != image["url"] {
		t.Fatalf("unexpected profile: %v", gotProfile)
	}
	call("delete_asset", assetInput{ID: image["id"].(string)}, true)
	profile.HeroImage = "/images/hero.jpg"
	call("save_site_profile", profile, false)
	profile.HeroImage = file["url"].(string)
	call("save_site_profile", profile, true)
	content := WorkContent{Title: "Test", Category: "game", Summary: "Summary", Description: "Description", Cover: image["url"].(string)}
	call("save_work", saveWorkInput{Slug: "mcp-test", Content: content}, false)
	r := releaseContent{Version: "1.0", PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), SizeBytes: 3, Notes: "test", URL: file["url"].(string)}
	call("save_release", releaseInput{Slug: "mcp-test", Release: r}, true)
	r.SizeBytes = 4
	call("save_release", releaseInput{Slug: "mcp-test", Release: r}, false)
	var before, after time.Time
	if err := db.QueryRow(t.Context(), "SELECT updated_at FROM works WHERE slug='mcp-test'").Scan(&before); err != nil {
		t.Fatal(err)
	}
	call("save_release", releaseInput{Slug: "mcp-test", Release: r}, false)
	if err := db.QueryRow(t.Context(), "SELECT updated_at FROM works WHERE slug='mcp-test'").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !before.Equal(after) {
		t.Fatal("identical release retry changed updatedAt")
	}
	got := call("get_work", slugInput{Slug: "mcp-test"}, false)
	releases := got["releases"].([]any)
	release := releases[0].(map[string]any)
	if release["publishedAt"] == nil || release["sizeBytes"] != float64(4) || release["work_slug"] != nil {
		t.Fatalf("unexpected release: %v", release)
	}
	if call("list_works", emptyInput{}, false)["works"] == nil {
		t.Fatal("works key missing")
	}
	if call("list_assets", emptyInput{}, false)["assets"] == nil {
		t.Fatal("assets key missing")
	}
	call("set_work_published", publishInput{Slug: "mcp-test", Published: true}, false)
	checkAsset(image, 200, "inline")
	checkAsset(file, 200, "attachment")
	call("delete_asset", assetInput{ID: image["id"].(string)}, true)
	call("delete_asset", assetInput{ID: file["id"].(string)}, true)
	call("delete_release", deleteReleaseInput{Slug: "mcp-test", Version: "1.0"}, true)
	call("set_work_published", publishInput{Slug: "mcp-test", Published: false}, false)
	checkAsset(image, 404, "")
	checkAsset(file, 404, "")
	call("delete_release", deleteReleaseInput{Slug: "mcp-test", Version: "1.0"}, false)
	call("delete_work", slugInput{Slug: "mcp-test"}, false)
	call("delete_asset", assetInput{ID: image["id"].(string)}, false)
	call("delete_asset", assetInput{ID: file["id"].(string)}, false)
}

func TestMediaReferenceURLValidation(t *testing.T) {
	for _, ref := range []string{"https://user:pass@example.com/a", "https://example.com/\\a", "https://example.com/a\n", "https://example.com/\x7f", "https://example.com/%0a", "https://example.com/%5c"} {
		if validateMediaReference(t.Context(), nil, ref, true) == nil {
			t.Errorf("accepted %q", ref)
		}
	}
	if err := validateMediaReference(t.Context(), nil, "https://example.com/a.png", true); err != nil {
		t.Fatal(err)
	}
}

func TestValidateSiteProfile(t *testing.T) {
	if validateSiteProfile(SiteProfile{}) == nil {
		t.Fatal("empty profile accepted")
	}
	p := SiteProfile{HeroDescription: "A", AuthorName: "B", AuthorBio: "C", HeroImage: "/images/hero.jpg", AuthorAvatar: "/images/author.jpg"}
	if err := validateSiteProfile(p); err != nil {
		t.Fatal(err)
	}
	p.AuthorName = strings.Repeat("名", 121)
	if validateSiteProfile(p) == nil {
		t.Fatal("oversized author name accepted")
	}
}
