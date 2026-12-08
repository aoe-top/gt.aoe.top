package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const managementBodyLimit = 48 << 20
const assetSizeLimit = 32 << 20

var managementSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

type managementOutput map[string]any
type slugInput struct {
	Slug string `json:"slug"`
}
type emptyInput struct{}
type saveWorkInput struct {
	Slug    string      `json:"slug"`
	Content WorkContent `json:"content"`
}
type publishInput struct {
	Slug      string `json:"slug"`
	Published bool   `json:"published"`
}
type releaseContent struct {
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"publishedAt"`
	SizeBytes   int64     `json:"sizeBytes"`
	Notes       string    `json:"notes"`
	URL         string    `json:"url"`
}
type releaseInput struct {
	Slug    string         `json:"slug"`
	Release releaseContent `json:"release"`
}
type deleteReleaseInput struct {
	Slug    string `json:"slug"`
	Version string `json:"version"`
}
type uploadInput struct {
	Filename string `json:"filename"`
	Data     string `json:"base64"`
}
type assetInput struct {
	ID string `json:"id"`
}

func managementTool[I any](s *mcp.Server, name, description string, f func(context.Context, I) (any, error)) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, _ *mcp.CallToolRequest, in I) (*mcp.CallToolResult, managementOutput, error) {
		value, err := f(ctx, in)
		if err != nil {
			return nil, managementOutput{}, err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return nil, nil, err
		}
		var output managementOutput
		err = json.Unmarshal(data, &output)
		return nil, output, err
	})
}

func managementHandler(db *pgxpool.Pool, token string) http.Handler {
	if strings.TrimSpace(token) == "" {
		return http.NotFoundHandler()
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "glosstrainer-management", Version: "1.0.0"}, nil)
	managementTool(s, "get_site_profile", "Read homepage introduction and author profile, including hero and avatar image references.", func(ctx context.Context, _ emptyInput) (any, error) {
		return readProfile(ctx, db)
	})
	managementTool(s, "save_site_profile", "Replace the complete homepage and author profile. Changes are immediately public. Images may use the built-in /images/hero.jpg and /images/author.webp, HTTPS, or uploaded image references.", func(ctx context.Context, profile SiteProfile) (any, error) {
		if err := validateSiteProfile(profile); err != nil {
			return nil, err
		}
		err := managementWrite(ctx, db, func(tx pgx.Tx) error {
			for _, ref := range []string{profile.HeroImage, profile.AuthorAvatar} {
				if ref == "/images/hero.jpg" || ref == "/images/author.webp" || ref == "/images/author.jpg" {
					continue
				}
				if err := validateMediaReference(ctx, tx, ref, true); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, "INSERT INTO site_profile(id,content) VALUES(true,$1) ON CONFLICT(id) DO UPDATE SET content=excluded.content WHERE site_profile.content IS DISTINCT FROM excluded.content", profile)
			return err
		})
		return profile, err
	})
	managementTool(s, "list_works", "List all works including drafts, publication status, content and counters.", func(ctx context.Context, _ emptyInput) (any, error) {
		rows, err := db.Query(ctx, `SELECT jsonb_build_object('slug',slug,'content',content,'published',published,'updatedAt',updated_at,'views',views,'likes',likes,'downloads',downloads) FROM works ORDER BY updated_at DESC,slug`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []json.RawMessage{}
		for rows.Next() {
			var v json.RawMessage
			if err := rows.Scan(&v); err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return map[string]any{"works": out}, rows.Err()
	})
	managementTool(s, "get_work", "Read a work including draft content and all releases.", func(ctx context.Context, in slugInput) (any, error) {
		var v json.RawMessage
		err := db.QueryRow(ctx, `SELECT jsonb_build_object('slug',slug,'content',content,'published',published,'updatedAt',updated_at,'releases',COALESCE((SELECT jsonb_agg(jsonb_build_object('version',version,'publishedAt',published_at,'sizeBytes',size_bytes,'notes',notes,'url',url) ORDER BY published_at DESC,id DESC) FROM releases r WHERE work_slug=w.slug),'[]'::jsonb)) FROM works w WHERE slug=$1`, in.Slug).Scan(&v)
		return v, err
	})
	managementTool(s, "save_work", "Create a draft or replace a work's complete content. Existing publication state is retained; changes to published works are immediately public. Retry-safe by slug.", func(ctx context.Context, in saveWorkInput) (any, error) {
		if !managementSlug.MatchString(in.Slug) {
			return nil, errors.New("slug must be 1-80 lowercase letters, digits or hyphens")
		}
		if err := validateWork(in.Content); err != nil {
			return nil, err
		}
		err := managementWrite(ctx, db, func(tx pgx.Tx) error {
			for _, ref := range append([]string{in.Content.Cover}, in.Content.Gallery...) {
				if err := validateMediaReference(ctx, tx, ref, true); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, `INSERT INTO works(slug,content) VALUES($1,$2) ON CONFLICT(slug) DO UPDATE SET content=excluded.content,updated_at=now() WHERE works.content IS DISTINCT FROM excluded.content`, in.Slug, in.Content)
			return err
		})
		return map[string]string{"slug": in.Slug}, err
	})
	managementTool(s, "set_work_published", "Publish or unpublish a work, idempotently. Publication requires valid content and at least one downloadable release.", func(ctx context.Context, in publishInput) (any, error) {
		err := managementWrite(ctx, db, func(tx pgx.Tx) error {
			var c WorkContent
			if err := tx.QueryRow(ctx, "SELECT content FROM works WHERE slug=$1 FOR UPDATE", in.Slug).Scan(&c); err != nil {
				return err
			}
			if in.Published {
				if err := validateWork(c); err != nil {
					return err
				}
				var count int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM releases WHERE work_slug=$1", in.Slug).Scan(&count); err != nil {
					return err
				}
				if count == 0 {
					return errors.New("add a release before publishing")
				}
			}
			_, err := tx.Exec(ctx, "UPDATE works SET published=$2,updated_at=now() WHERE slug=$1 AND published IS DISTINCT FROM $2", in.Slug, in.Published)
			return err
		})
		return in, err
	})
	managementTool(s, "delete_work", "Permanently delete a work and its releases. Uploaded assets are retained. Retry-safe.", func(ctx context.Context, in slugInput) (any, error) {
		err := managementWrite(ctx, db, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, "DELETE FROM works WHERE slug=$1", in.Slug); return err })
		return in, err
	})
	managementTool(s, "save_release", "Add or replace a release by work slug and version, retry-safe. publishedAt must be RFC3339; URL must be HTTPS or an uploaded non-image asset.", func(ctx context.Context, in releaseInput) (any, error) {
		r := in.Release
		if strings.TrimSpace(r.Version) == "" || len(r.Version) > 100 || r.PublishedAt.IsZero() || r.SizeBytes < 0 || len(r.Notes) > 100000 {
			return nil, errors.New("invalid version, publishedAt, sizeBytes or notes")
		}
		err := managementWrite(ctx, db, func(tx pgx.Tx) error {
			if err := validateMediaReference(ctx, tx, r.URL, false); err != nil {
				return err
			}
			if strings.HasPrefix(r.URL, "/media/") {
				var actual int64
				if err := tx.QueryRow(ctx, "SELECT octet_length(data) FROM assets WHERE id=$1", strings.TrimPrefix(r.URL, "/media/")).Scan(&actual); err != nil {
					return err
				}
				if r.SizeBytes != actual {
					return fmt.Errorf("sizeBytes must match uploaded file: %d", actual)
				}
			}
			tag, err := tx.Exec(ctx, `INSERT INTO releases(work_slug,version,published_at,size_bytes,notes,url) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(work_slug,version) DO UPDATE SET published_at=excluded.published_at,size_bytes=excluded.size_bytes,notes=excluded.notes,url=excluded.url WHERE (releases.published_at,releases.size_bytes,releases.notes,releases.url) IS DISTINCT FROM (excluded.published_at,excluded.size_bytes,excluded.notes,excluded.url)`, in.Slug, r.Version, r.PublishedAt, r.SizeBytes, r.Notes, r.URL)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return nil
			}
			_, err = tx.Exec(ctx, "UPDATE works SET updated_at=now() WHERE slug=$1", in.Slug)
			return err
		})
		return in, err
	})
	managementTool(s, "delete_release", "Delete a release by slug and version. Unpublish first before removing the last release of a published work. Retry-safe.", func(ctx context.Context, in deleteReleaseInput) (any, error) {
		err := managementWrite(ctx, db, func(tx pgx.Tx) error {
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM works WHERE slug=$1 AND published AND EXISTS(SELECT 1 FROM releases WHERE work_slug=$1 AND version=$2) AND (SELECT count(*) FROM releases WHERE work_slug=$1)=1)`, in.Slug, in.Version).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return errors.New("unpublish before deleting the last release")
			}
			tag, err := tx.Exec(ctx, "DELETE FROM releases WHERE work_slug=$1 AND version=$2", in.Slug, in.Version)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				_, err = tx.Exec(ctx, "UPDATE works SET updated_at=now() WHERE slug=$1", in.Slug)
			}
			return err
		})
		return in, err
	})
	managementTool(s, "upload_asset", "Upload base64 bytes (maximum 32 MiB). Images: PNG/JPEG/GIF/WebP (maximum 8 MiB); downloads: ZIP/gzip/PDF/octet-stream. Deduplicates identical filename, MIME and bytes for safe retries. Returns /media/{id}.", func(ctx context.Context, in uploadInput) (any, error) {
		data, mime, err := validateUpload(in)
		if err != nil {
			return nil, err
		}
		var id string
		err = managementWrite(ctx, db, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, "SELECT id::text FROM assets WHERE filename=$1 AND mime=$2 AND data=$3 LIMIT 1", in.Filename, mime, data).Scan(&id)
			if err == nil {
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			return tx.QueryRow(ctx, "INSERT INTO assets(filename,mime,data) VALUES($1,$2,$3) RETURNING id::text", in.Filename, mime, data).Scan(&id)
		})
		return map[string]any{"id": id, "url": "/media/" + id, "mime": mime, "sizeBytes": len(data)}, err
	})
	managementTool(s, "list_assets", "List uploaded asset metadata without file bytes.", func(ctx context.Context, _ emptyInput) (any, error) {
		rows, err := db.Query(ctx, "SELECT jsonb_build_object('id',id,'filename',filename,'mime',mime,'sizeBytes',octet_length(data),'createdAt',created_at,'url','/media/'||id::text) FROM assets ORDER BY created_at DESC,id")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []json.RawMessage{}
		for rows.Next() {
			var v json.RawMessage
			if err := rows.Scan(&v); err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return map[string]any{"assets": out}, rows.Err()
	})
	managementTool(s, "delete_asset", "Delete an unreferenced asset. References from both drafts and published works/releases prevent deletion. Retry-safe.", func(ctx context.Context, in assetInput) (any, error) {
		if !mediaID.MatchString(in.ID) {
			return nil, errors.New("invalid asset id")
		}
		err := managementWrite(ctx, db, func(tx pgx.Tx) error {
			var used bool
			ref := "/media/" + in.ID
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM works WHERE content->>'cover'=$1 OR COALESCE(content->'gallery','[]'::jsonb) ? $1) OR EXISTS(SELECT 1 FROM releases WHERE url=$1) OR EXISTS(SELECT 1 FROM site_profile WHERE content->>'heroImage'=$1 OR content->>'authorAvatar'=$1)`, ref).Scan(&used); err != nil {
				return err
			}
			if used {
				return errors.New("asset is referenced by a work, release or site profile")
			}
			_, err := tx.Exec(ctx, "DELETE FROM assets WHERE id=$1", in.ID)
			return err
		})
		return in, err
	})
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: managementBodyLimit})
	expected := sha256.Sum256([]byte("Bearer " + token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "browser origins are not allowed", http.StatusForbidden)
			return
		}
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got[:], expected[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="management"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		r.Body = http.MaxBytesReader(w, r.Body, managementBodyLimit)
		transport.ServeHTTP(w, r.WithContext(ctx))
	})
}

func managementWrite(ctx context.Context, db *pgxpool.Pool, f func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(761924086)"); err != nil {
			return err
		}
		return f(tx)
	})
}

func validateWork(c WorkContent) error {
	if strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Summary) == "" || strings.TrimSpace(c.Category) == "" || strings.TrimSpace(c.Description) == "" || c.Cover == "" {
		return errors.New("title, category, summary, description and cover are required")
	}
	data, _ := json.Marshal(c)
	if len(data) > 256<<10 || len(c.Gallery) > 100 || len(c.Features) > 100 || len(c.Instructions) > 100 {
		return errors.New("work content is too large")
	}
	return nil
}

func validateMediaReference(ctx context.Context, tx pgx.Tx, ref string, image bool) error {
	decoded, decodeErr := url.PathUnescape(ref)
	if decodeErr != nil {
		return errors.New("invalid media URL escaping")
	}
	if strings.ContainsAny(decoded, "\\") || strings.ContainsFunc(decoded, func(r rune) bool { return r < 32 || r == 127 }) {
		return errors.New("media URL contains forbidden characters")
	}
	if len(ref) > 2048 {
		return errors.New("media URL is too long")
	}
	u, err := url.Parse(ref)
	if err != nil {
		return errors.New("invalid media URL")
	}
	if u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
		return nil
	}
	if strings.HasPrefix(ref, "/media/") && mediaID.MatchString(strings.TrimPrefix(ref, "/media/")) {
		var mime string
		if err := tx.QueryRow(ctx, "SELECT mime FROM assets WHERE id=$1", strings.TrimPrefix(ref, "/media/")).Scan(&mime); err != nil {
			return fmt.Errorf("asset does not exist: %w", err)
		}
		if strings.HasPrefix(mime, "image/") != image {
			return errors.New("asset type does not match reference purpose")
		}
		return nil
	}
	if image && strings.HasPrefix(ref, "/media/seed/") && path.Clean(ref) == ref {
		data, err := catalogFiles.ReadFile("seed/media/" + strings.TrimPrefix(ref, "/media/seed/"))
		if err == nil && strings.HasPrefix(http.DetectContentType(data), "image/") {
			return nil
		}
	}
	return errors.New("expected HTTPS URL or existing local media of the correct type")
}

func validateUpload(in uploadInput) ([]byte, string, error) {
	if in.Filename == "" || len(in.Filename) > 200 || path.Base(in.Filename) != in.Filename || strings.ContainsAny(in.Filename, "\\\r\n\x00") {
		return nil, "", errors.New("invalid filename")
	}
	if len(in.Data) > base64.StdEncoding.EncodedLen(assetSizeLimit) {
		return nil, "", errors.New("asset exceeds 32 MiB")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(in.Data)
	if err != nil || len(data) == 0 || len(data) > assetSizeLimit {
		return nil, "", errors.New("invalid base64 or asset size")
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		if len(data) > 8<<20 {
			return nil, "", errors.New("image exceeds 8 MiB")
		}
	case "application/zip", "application/x-gzip", "application/pdf", "application/octet-stream":
	default:
		return nil, "", errors.New("unsupported file type; SVG, HTML and executable scripts are forbidden")
	}
	return data, mime, nil
}

func validateSiteProfile(profile SiteProfile) error {
	for _, field := range []struct {
		name, value string
		limit       int
	}{
		{"heroDescription", profile.HeroDescription, 2000}, {"authorName", profile.AuthorName, 120}, {"authorBio", profile.AuthorBio, 6000}, {"authorAvatar", profile.AuthorAvatar, 2048}, {"heroImage", profile.HeroImage, 2048},
	} {
		if strings.TrimSpace(field.value) == "" || len([]rune(field.value)) > field.limit {
			return fmt.Errorf("%s is required and must contain at most %d characters", field.name, field.limit)
		}
	}
	return nil
}
