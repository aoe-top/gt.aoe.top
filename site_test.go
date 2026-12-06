package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A unique schema keeps these integration checks independent of user data and other test runs.
func testDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the PostgreSQL integration tests")
	}
	ctx := t.Context()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "gt_test_" + strings.ToLower(rand.Text())
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+ident+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	conf, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	conf.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPublicCatalogIntegration(t *testing.T) {
	db := testDatabase(t)
	ctx := t.Context()
	works, err := listWorks(ctx, db)
	if err != nil || len(works) == 0 {
		t.Fatalf("initial catalog empty: %v", err)
	}
	slug := works[0].Slug
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(`<html><head><!--site-meta--></head><body><div id="root"></div></body></html>`), 0600); err != nil {
		t.Fatal(err)
	}
	handler, err := siteRoutes(db, dir, "https://gt.example", "", "", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string, want int) *http.Response {
		t.Helper()
		resp, err := client.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		if resp.StatusCode != want {
			t.Fatalf("%s: HTTP %d, want %d", path, resp.StatusCode, want)
		}
		return resp
	}
	get("/", 200)
	get("/works/"+slug, 200)
	get("/downloads/"+slug, 200)
	get("/sitemap.xml", 200)
	get("/works/missing", 404)
	get("/mcp", 404)
	get("/api/downloads/-1", 404)
	detailResponse := func() detail {
		resp := get("/api/works/"+slug, 200)
		var d detail
		if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := detailResponse()
	if len(d.Releases) == 0 || d.Liked || d.Work.Views != 1 {
		t.Fatalf("unexpected first read: %s, %d releases, liked=%v, views=%d", slug, len(d.Releases), d.Liked, d.Work.Views)
	}
	conn, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp/public", HTTPClient: client, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tools, err := conn.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "like_work" {
		t.Fatalf("unexpected public tools: %v, %v", tools, err)
	}
	for range 2 {
		res, err := conn.CallTool(ctx, &mcp.CallToolParams{Name: "like_work", Arguments: map[string]string{"slug": slug}})
		if err != nil || res.IsError {
			t.Fatalf("calling like_work: %v %v", res, err)
		}
	}
	d = detailResponse()
	if !d.Liked || d.Work.Likes != 1 {
		t.Fatalf("liked=%v likes=%d", d.Liked, d.Work.Likes)
	}
	if _, err := db.Exec(ctx, "UPDATE works SET published=false WHERE slug=$1", slug); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	get("/works/"+slug, 404)
	get("/api/works/"+slug, 404)
}
