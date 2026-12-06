package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type site struct {
	db            *pgxpool.Pool
	origin, index string
	logger        *slog.Logger
}

func siteRoutes(db *pgxpool.Pool, webDir, origin, token, webhookSecret string, logger *slog.Logger) (http.Handler, error) {
	index, err := os.ReadFile(filepath.Join(webDir, "index.html"))
	if err != nil {
		return nil, fmt.Errorf("reading frontend (run yarn build in web first): %w", err)
	}
	s := &site{db: db, origin: origin, index: string(index), logger: logger}
	mux := http.NewServeMux()
	mux.Handle("POST /webhooks/github", githubReleaseHook(db, webhookSecret, publicGitHubRelease, logger))
	mux.Handle("GET /assets/", http.FileServer(http.Dir(webDir)))
	files, err := os.ReadDir(webDir)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if file.Name() == "index.html" || file.Name() == "assets" {
			continue
		}
		path := "/" + file.Name()
		if file.IsDir() {
			path += "/"
		}
		mux.Handle("GET "+path, http.FileServer(http.Dir(webDir)))
	}
	media, err := fs.Sub(catalogFiles, "seed/media")
	if err != nil {
		return nil, err
	}
	mux.Handle("GET /media/seed/", http.StripPrefix("/media/seed/", http.FileServer(http.FS(media))))
	mux.HandleFunc("GET /media/{id}", s.asset)
	mux.HandleFunc("GET /api/site-profile", func(w http.ResponseWriter, r *http.Request) {
		profile, err := readProfile(r.Context(), db)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, 200, profile)
	})
	mux.HandleFunc("GET /api/works", s.works)
	mux.HandleFunc("GET /api/works/{slug}", s.details)
	mux.HandleFunc("GET /api/downloads/{id}", s.download)
	management, public := managementHandler(db, token), s.likeHandler()
	for _, method := range []string{"GET", "POST", "DELETE"} {
		mux.Handle(method+" /mcp", management)
		mux.Handle(method+" /mcp/public", public)
	}
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "User-agent: *\nDisallow: /mcp\nDisallow: /api/\nSitemap: %s/sitemap.xml\n", origin)
	})
	mux.HandleFunc("GET /sitemap.xml", s.sitemap)
	mux.HandleFunc("GET /", s.page)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		mux.ServeHTTP(w, r)
	}), nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (s *site) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, 404, map[string]string{"error": "内容不存在"})
		return
	}
	s.logger.Error("serving catalog", "error", err)
	writeJSON(w, 500, map[string]string{"error": "暂时无法读取内容"})
}
func (s *site) works(w http.ResponseWriter, r *http.Request) {
	works, err := listWorks(r.Context(), s.db)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"works": works})
}

const visitorCookie = "gt_visitor"

var visitorPattern = regexp.MustCompile(`^[A-Z2-7]{26,64}$`)

func visitorID(r *http.Request) string {
	c, err := r.Cookie(visitorCookie)
	if err != nil || !visitorPattern.MatchString(c.Value) {
		return ""
	}
	return c.Value
}
func ensureVisitor(w http.ResponseWriter, r *http.Request) string {
	id := visitorID(r)
	if id != "" {
		return id
	}
	id = rand.Text()
	http.SetCookie(w, &http.Cookie{Name: visitorCookie, Value: id, Path: "/", MaxAge: 31536000, HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
	return id
}
func (s *site) details(w http.ResponseWriter, r *http.Request) {
	d, err := workDetail(r.Context(), s.db, r.PathValue("slug"), ensureVisitor(w, r), r.Method == http.MethodGet)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, d)
}

type likeInput struct {
	Slug string `json:"slug" jsonschema:"Published work slug"`
}
type likeResult struct {
	Likes int64 `json:"likes"`
	Liked bool  `json:"liked"`
}
type visitorKey struct{}

func (s *site) likeHandler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "glosstrainer-public", Version: "1.0.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "like_work", Description: "为已发布作品点赞，每个访客对同一作品只计一次。"}, s.likeWork)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 8192})
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := ensureVisitor(w, r)
		w.Header().Set("Cache-Control", "no-store")
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, id)))
	}))
}
func (s *site) likeWork(ctx context.Context, _ *mcp.CallToolRequest, in likeInput) (*mcp.CallToolResult, likeResult, error) {
	visitor, _ := ctx.Value(visitorKey{}).(string)
	var res likeResult
	if visitor == "" {
		return nil, res, errors.New("无法识别访客")
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT likes FROM works WHERE published AND slug=$1 FOR UPDATE", in.Slug).Scan(&res.Likes); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "INSERT INTO work_likes(work_slug, visitor) VALUES($1,$2) ON CONFLICT DO NOTHING", in.Slug, visitor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			return tx.QueryRow(ctx, "UPDATE works SET likes=likes+1 WHERE slug=$1 RETURNING likes", in.Slug).Scan(&res.Likes)
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, res, errors.New("作品不存在")
	}
	if err != nil {
		s.logger.Error("recording like", "error", err)
		return nil, res, errors.New("点赞失败")
	}
	res.Liked = true
	return nil, res, nil
}

func (s *site) download(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		s.fail(w, pgx.ErrNoRows)
		return
	}
	var target string
	err = pgx.BeginFunc(r.Context(), s.db, func(tx pgx.Tx) error {
		var slug string
		err := tx.QueryRow(r.Context(), `SELECT r.url,w.slug FROM releases r JOIN works w ON w.slug=r.work_slug WHERE r.id=$1 AND w.published`, id).Scan(&target, &slug)
		if err != nil {
			return err
		}
		u, err := url.Parse(target)
		if err != nil || !((u.Scheme == "https" && u.Host != "" && u.User == nil) || (mediaID.MatchString(strings.TrimPrefix(target, "/media/")) && strings.HasPrefix(target, "/media/"))) {
			return errors.New("invalid stored download URL")
		}
		if r.Method == http.MethodHead {
			return nil
		}
		tag, err := tx.Exec(r.Context(), "UPDATE works SET downloads=downloads+1 WHERE slug=$1 AND published", slug)
		if err == nil && tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

var mediaID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (s *site) asset(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(r.PathValue("id"))
	if !mediaID.MatchString(id) {
		s.fail(w, pgx.ErrNoRows)
		return
	}
	var name, kind string
	var data []byte
	var created time.Time
	err := s.db.QueryRow(r.Context(), `
		SELECT filename,mime,data,created_at FROM assets WHERE id=$1 AND (
			EXISTS (SELECT 1 FROM works WHERE published AND (content->>'cover'=$2 OR (content->'gallery') ? $2))
			OR EXISTS (SELECT 1 FROM releases r JOIN works w ON w.slug=r.work_slug WHERE w.published AND r.url=$2)
            OR EXISTS (SELECT 1 FROM site_profile WHERE content->>'heroImage'=$2 OR content->>'authorAvatar'=$2)
		)`, id, "/media/"+id).Scan(&name, &kind, &data, &created)
	if err != nil {
		s.fail(w, err)
		return
	}
	disposition := "attachment"
	switch kind {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		disposition = "inline"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, name, created, bytes.NewReader(data))
}
