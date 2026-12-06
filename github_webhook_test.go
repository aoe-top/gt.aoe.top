package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const hookTestSecret = "webhook-test-secret"

func hookRequest(t *testing.T, h http.Handler, event, delivery string, payload githubEvent, secret string) int {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	req := httptest.NewRequest("POST", "/webhooks/github", bytes.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("X-GitHub-Delivery", delivery)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestGitHubHookBoundary(t *testing.T) {
	h := githubReleaseHook(nil, hookTestSecret, nil, slog.Default())
	event := githubEvent{}
	event.Repository.ID = releaseRepositoryID
	event.Repository.Name = releaseRepository
	for _, tc := range []struct {
		name, event, secret string
		want                int
	}{
		{"ping", "ping", hookTestSecret, 204}, {"wrong signature", "ping", "wrong", 401},
		{"unrelated event", "push", hookTestSecret, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := hookRequest(t, h, tc.event, "", event, tc.secret); got != tc.want {
				t.Errorf("status %d", got)
			}
		})
	}
	event.Repository.ID++
	if got := hookRequest(t, h, "ping", "", event, hookTestSecret); got != 403 {
		t.Errorf("foreign repository status %d", got)
	}
	if got := hookRequest(t, githubReleaseHook(nil, "", nil, nil), "ping", "", event, ""); got != 404 {
		t.Errorf("disabled status %d", got)
	}
}

func TestGitHubReleaseLifecycle(t *testing.T) {
	db := testDatabase(t)
	ctx := t.Context()
	const id int64 = 426416502 // existing seed row to adopt
	var originalID int64
	if err := db.QueryRow(ctx, "SELECT id FROM releases WHERE github_id=$1", id).Scan(&originalID); err != nil {
		t.Fatal(err)
	}
	slug := "black-myth-wukong"
	r := &githubRelease{ID: id, Tag: "BlackMythWukong/v1.1.0", PublishedAt: time.Now().UTC().Truncate(time.Second), Body: "updated notes"}
	newAsset := func(tag, version string) githubAsset {
		name := "GlossTrainer-BlackMythWukong-" + version + "-win64.zip"
		return githubAsset{Name: name, State: "uploaded", Size: 4096, URL: "https://github.com/" + releaseRepository + "/releases/download/" + tag + "/" + name}
	}
	r.Assets = []githubAsset{{Name: "SHA256SUMS.txt", State: "uploaded", Size: 25}, newAsset(r.Tag, "v1.1.0")}
	var lookupErr error
	lookups := 0
	h := githubReleaseHook(db, hookTestSecret, func(_ context.Context, sourceID int64) (*githubRelease, error) {
		lookups++
		if sourceID != id {
			t.Fatalf("unexpected release ID %d", sourceID)
		}
		return r, lookupErr
	}, slog.Default())
	send := func(action string, delivery, want int) {
		t.Helper()
		event := githubEvent{Action: action}
		event.Repository.ID = releaseRepositoryID
		event.Repository.Name = releaseRepository
		event.Release.ID = id
		got := hookRequest(t, h, "release", fmt.Sprintf("00000000-0000-4000-a000-%012d", delivery), event, hookTestSecret)
		if got != want {
			t.Fatalf("%s HTTP %d want %d", action, got, want)
		}
	}
	expectCount := func(want int) {
		t.Helper()
		var n int
		if err := db.QueryRow(ctx, "SELECT count(*) FROM releases WHERE github_id=$1", id).Scan(&n); err != nil || n != want {
			t.Fatalf("linked records %d want %d (%v)", n, want, err)
		}
	}
	send("published", 1, 204)
	d, err := workDetail(ctx, db, slug, "", false)
	if err != nil || d.Work.SizeBytes != 4096 || d.Releases[0].ID != originalID || d.Releases[0].Notes != "updated notes" {
		t.Fatalf("seed was not updated in place: %v", err)
	}
	send("published", 1, 204)
	if lookups != 1 {
		t.Fatal("duplicate contacted GitHub")
	}
	r.Tag = "BlackMythWukong/v9.4.1"
	r.Assets = []githubAsset{newAsset(r.Tag, "v9.4.1")}
	lookupErr = errors.New("temporary rate limit")
	send("edited", 2, 503)
	expectCount(1)
	lookupErr = nil
	send("edited", 2, 204)
	d, err = workDetail(ctx, db, slug, "", false)
	if err != nil || d.Work.Version != "v9.4.1" || len(d.Releases) != 4 || d.Releases[0].ID != originalID || d.Releases[0].URL != r.Assets[0].URL {
		t.Fatalf("unexpected renamed release: %v", err)
	}
	r.Prerelease = true
	send("prereleased", 3, 204)
	expectCount(0)
	r.Prerelease = false
	send("released", 4, 204)
	expectCount(1)
	// A stale unpublish signal must not undo a release that is public again.
	send("unpublished", 5, 204)
	expectCount(1)
	r = nil
	send("deleted", 6, 204)
	expectCount(0)
	send("deleted", 6, 204)
	expectCount(0)
	// A manually maintained download with the same version belongs to the editor.
	if _, err := db.Exec(ctx, "INSERT INTO releases(work_slug,version,published_at,size_bytes,notes,url) VALUES($1,'v9.4.1',now(),42,'manual','https://example.com/editor.zip')", slug); err != nil {
		t.Fatal(err)
	}
	r = &githubRelease{ID: id, Tag: "BlackMythWukong/v9.4.1", PublishedAt: time.Now(), Assets: []githubAsset{newAsset("BlackMythWukong/v9.4.1", "v9.4.1")}}
	send("published", 7, 409)
	var u string
	if err := db.QueryRow(ctx, "SELECT url FROM releases WHERE work_slug=$1 AND version='v9.4.1'", slug).Scan(&u); err != nil || u != "https://example.com/editor.zip" {
		t.Fatalf("manual edit lost: %v", err)
	}
}

func TestGitHubPackageSelection(t *testing.T) {
	for _, tc := range []struct {
		tag, game, version string
		id                 int64
		want               bool
	}{
		{"DnDG/v1.2.3", "DnDG", "v1.2.3", 1, true},
		{"PhantomBladeZero/v2.0.0", "PhantomBladeZero", "v2.0.0", 2, true},
		{"v0.3.4", "BlackMythWukong", "v0.3.4", 422894883, true},
		{"v0.3.4", "BlackMythWukong", "v0.3.4", 42, false},
		{"Other/v1.0.0", "Other", "v1.0.0", 3, false},
	} {
		name := "GlossTrainer-" + tc.game + "-" + tc.version + "-win64.zip"
		r := githubRelease{Tag: tc.tag, ID: tc.id, Assets: []githubAsset{{Name: name, Size: 1, State: "uploaded", URL: "https://github.com/" + releaseRepository + "/releases/download/" + tc.tag + "/" + name}}}
		_, _, asset := r.packageForGame()
		if (asset != nil) != tc.want {
			t.Errorf("unexpected package for %s (%d)", tc.tag, tc.id)
		}
		r.Assets[0].URL = "https://example.com/" + name
		if _, _, asset := r.packageForGame(); asset != nil {
			t.Error("unrelated URL accepted")
		}
	}
}
