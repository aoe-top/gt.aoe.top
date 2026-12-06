package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const releaseRepository = "GlossMod/GlossTrainer"
const releaseRepositoryID = 730932570

var gameSlugs = map[string]string{
	"BlackMythWukong":  "black-myth-wukong",
	"PhantomBladeZero": "phantom-blade-zero",
	"DnDG":             "dungeons-degenerate-gamblers",
}
var gameVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$`)
var errReleaseConflict = errors.New("another release already owns this work and version")
var errReleaseUnavailable = errors.New("published release not yet visible on GitHub")

type githubAsset struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Size  int64  `json:"size"`
	URL   string `json:"browser_download_url"`
}
type githubRelease struct {
	ID          int64         `json:"id"`
	Tag         string        `json:"tag_name"`
	PublishedAt time.Time     `json:"published_at"`
	Body        string        `json:"body"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	Assets      []githubAsset `json:"assets"`
}
type githubEvent struct {
	Action     string `json:"action"`
	Repository struct {
		ID   int64  `json:"id"`
		Name string `json:"full_name"`
	} `json:"repository"`
	Release struct {
		ID         int64 `json:"id"`
		Draft      bool  `json:"draft"`
		Prerelease bool  `json:"prerelease"`
	} `json:"release"`
}

type releaseLookup func(context.Context, int64) (*githubRelease, error)

// A delivery is a signal to read the current release, not a snapshot to replay:
// GitHub can deliver an older edit after a more recent one.
func publicGitHubRelease(ctx context.Context, id int64) (*githubRelease, error) {
	endpoint := "https://api.github.com/repos/" + releaseRepository + "/releases/" + strconv.FormatInt(id, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GlossTrainer-website")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub release lookup: HTTP %d", res.StatusCode)
	}
	var release githubRelease
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&release); err != nil {
		return nil, err
	}
	if release.ID != id || release.Tag == "" {
		return nil, errors.New("incomplete GitHub release response")
	}
	return &release, nil
}

func validGitHubSignature(body []byte, signature, secret string) bool {
	value, ok := strings.CutPrefix(signature, "sha256=")
	if !ok || len(value) != sha256.Size*2 {
		return false
	}
	want, err := hex.DecodeString(value)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(want, mac.Sum(nil))
}

func githubReleaseHook(db *pgxpool.Pool, secret string, lookup releaseLookup, logger *slog.Logger) http.Handler {
	if strings.TrimSpace(secret) == "" {
		return http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				http.Error(w, "payload too large", 413)
			} else {
				http.Error(w, "invalid payload", 400)
			}
			return
		}
		if !validGitHubSignature(body, r.Header.Get("X-Hub-Signature-256"), secret) {
			http.Error(w, "invalid signature", 401)
			return
		}
		var event githubEvent
		if err := json.Unmarshal(body, &event); err != nil {
			http.Error(w, "invalid JSON", 400)
			return
		}
		if event.Repository.ID != releaseRepositoryID || !strings.EqualFold(event.Repository.Name, releaseRepository) {
			http.Error(w, "unexpected repository", 403)
			return
		}
		switch r.Header.Get("X-GitHub-Event") {
		case "ping":
			w.WriteHeader(http.StatusNoContent)
			return
		case "release":
		default:
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch event.Action {
		case "created", "published", "edited", "released", "prereleased", "unpublished", "deleted":
		default:
			w.WriteHeader(http.StatusNoContent)
			return
		}
		delivery := r.Header.Get("X-GitHub-Delivery")
		if !mediaID.MatchString(strings.ToLower(delivery)) || event.Release.ID <= 0 {
			http.Error(w, "invalid event identity", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, "INSERT INTO github_deliveries(id) VALUES($1) ON CONFLICT DO NOTHING", delivery)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			// Serialize the authoritative read and write for this release across instances.
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", -event.Release.ID); err != nil {
				return err
			}
			release, err := lookup(ctx, event.Release.ID)
			if err != nil {
				return err
			}
			if release == nil && !(event.Action == "deleted" || event.Action == "unpublished" || event.Release.Draft || event.Release.Prerelease) {
				// The public API can momentarily lag publication. Leave this delivery retryable.
				return errReleaseUnavailable
			}
			if err := syncGitHubRelease(ctx, tx, event.Release.ID, release); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "DELETE FROM github_deliveries WHERE received_at < now() - interval '30 days'")
			return err
		})
		if err != nil {
			logger.Warn("GitHub release sync failed", "delivery", delivery, "release", event.Release.ID, "error", err)
			if errors.Is(err, errReleaseConflict) {
				http.Error(w, "version ownership conflict", 409)
				return
			}
			http.Error(w, "release sync unavailable; redeliver this event", 503)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// Match only the game-specific Windows package. The earliest Wukong release
// predates per-game tags, so its verified identity is explicitly supported.
func (r githubRelease) packageForGame() (string, string, *githubAsset) {
	game, version, ok := strings.Cut(r.Tag, "/")
	if !ok && r.Tag == "v0.3.4" && r.ID == 422894883 {
		game, version = "BlackMythWukong", r.Tag
	}
	slug := gameSlugs[game]
	if slug == "" || !gameVersion.MatchString(version) {
		return "", "", nil
	}
	name := "GlossTrainer-" + game + "-" + version + "-win64.zip"
	path := "/" + releaseRepository + "/releases/download/" + r.Tag + "/" + name
	for i := range r.Assets {
		a := &r.Assets[i]
		if a.Name != name || a.State != "uploaded" || a.Size <= 0 {
			continue
		}
		u, err := url.Parse(a.URL)
		if err == nil && u.Scheme == "https" && u.Host == "github.com" && u.User == nil && u.Path == path && u.RawQuery == "" && u.Fragment == "" {
			return slug, version, a
		}
	}
	return slug, version, nil
}

func syncGitHubRelease(ctx context.Context, tx pgx.Tx, id int64, r *githubRelease) error {
	// Share the existing catalog write lock with editors only during the DB changes.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(761924086)"); err != nil {
		return err
	}
	var slug, version string
	var asset *githubAsset
	if r != nil && !r.Draft && !r.Prerelease {
		slug, version, asset = r.packageForGame()
		if asset != nil && r.PublishedAt.IsZero() {
			return errors.New("release missing publication date")
		}
	}
	if asset == nil {
		// Only remove rows explicitly associated with this GitHub release.
		_, err := tx.Exec(ctx, `WITH removed AS (DELETE FROM releases WHERE github_id=$1 RETURNING work_slug)
			UPDATE works SET updated_at=now() WHERE slug IN (SELECT work_slug FROM removed)`, id)
		return err
	}
	var previousSlug string
	err := tx.QueryRow(ctx, "SELECT work_slug FROM releases WHERE github_id=$1", id).Scan(&previousSlug)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM works WHERE slug=$1)", slug).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("work %q has not been configured", slug)
	}
	tag, err := tx.Exec(ctx, `INSERT INTO releases(github_id,work_slug,version,published_at,size_bytes,notes,url)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(github_id) WHERE github_id IS NOT NULL DO UPDATE SET
			(work_slug,version,published_at,size_bytes,notes,url)=(excluded.work_slug,excluded.version,excluded.published_at,excluded.size_bytes,excluded.notes,excluded.url)
		WHERE (releases.work_slug,releases.version,releases.published_at,releases.size_bytes,releases.notes,releases.url)
			IS DISTINCT FROM (excluded.work_slug,excluded.version,excluded.published_at,excluded.size_bytes,excluded.notes,excluded.url)`,
		id, slug, version, r.PublishedAt, asset.Size, r.Body, asset.URL)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errReleaseConflict
	}
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE works SET updated_at=now() WHERE slug=$1 OR slug=$2", slug, previousSlug)
	return err
}
