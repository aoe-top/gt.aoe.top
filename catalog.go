package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql seed/catalog.json seed/media
var catalogFiles embed.FS

type WorkContent struct {
	Title        string   `json:"title"`
	EnglishTitle string   `json:"englishTitle"`
	Category     string   `json:"category"`
	Summary      string   `json:"summary"`
	Description  string   `json:"description"`
	Platform     string   `json:"platform"`
	Cover        string   `json:"cover"`
	Gallery      []string `json:"gallery"`
	Features     []string `json:"features"`
	Instructions []string `json:"instructions"`
}

type Work struct {
	WorkContent
	Slug      string    `json:"slug"`
	Version   string    `json:"version"`
	SizeBytes int64     `json:"sizeBytes"`
	UpdatedAt time.Time `json:"updatedAt"`
	Views     int64     `json:"views"`
	Likes     int64     `json:"likes"`
	Downloads int64     `json:"downloads"`
}

type Release struct {
	ID          int64     `json:"id"`
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"publishedAt"`
	SizeBytes   int64     `json:"sizeBytes"`
	Notes       string    `json:"notes"`
	URL         string    `json:"url"`
}

func migrate(ctx context.Context, db *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Serialize bootstrapping when several web instances start together.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(761924085)"); err != nil {
			return err
		}
		schema, err := catalogFiles.ReadFile("schema.sql")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(schema)); err != nil {
			return err
		}
		for _, name := range []string{"initial-catalog", "github-release-identities"} {
			tag, err := tx.Exec(ctx, "INSERT INTO site_migrations(name) VALUES ($1) ON CONFLICT DO NOTHING", name)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			if err := applyCatalogSeed(ctx, tx, name); err != nil {
				return err
			}
		}
		return nil
	})
}

type seedRelease struct {
	Release
	GitHubID int64 `json:"githubId"`
}

// The identity migration also runs on existing databases. Match the seeded URLs
// exactly so a manually replaced download remains under editorial control.
func applyCatalogSeed(ctx context.Context, tx pgx.Tx, name string) error {
	data, err := catalogFiles.ReadFile("seed/catalog.json")
	if err != nil {
		return err
	}
	var works []struct {
		WorkContent
		Slug     string        `json:"slug"`
		Releases []seedRelease `json:"releases"`
	}
	if err := json.Unmarshal(data, &works); err != nil {
		return fmt.Errorf("decoding initial catalog: %w", err)
	}
	for _, w := range works {
		if name == "github-release-identities" {
			for _, r := range w.Releases {
				if _, err := tx.Exec(ctx, `UPDATE releases SET github_id=$1 WHERE work_slug=$2 AND version=$3 AND url=$4 AND github_id IS NULL`, r.GitHubID, w.Slug, r.Version, r.URL); err != nil {
					return err
				}
			}
			continue
		}
		updated := time.Time{}
		for _, r := range w.Releases {
			if r.PublishedAt.After(updated) {
				updated = r.PublishedAt
			}
		}
		if updated.IsZero() {
			return fmt.Errorf("initial work %q has no dated release", w.Slug)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO works(slug, content, published, updated_at) VALUES($1,$2,true,$3)`, w.Slug, w.WorkContent, updated); err != nil {
			return err
		}
		for _, r := range w.Releases {
			if _, err := tx.Exec(ctx, `INSERT INTO releases(work_slug,version,published_at,size_bytes,notes,url) VALUES($1,$2,$3,$4,$5,$6)`, w.Slug, r.Version, r.PublishedAt, r.SizeBytes, r.Notes, r.URL); err != nil {
				return err
			}
		}
	}
	return nil
}

const workSelect = `
	SELECT w.slug,w.content,w.updated_at,w.views,w.likes,w.downloads,
		COALESCE(r.version,''),COALESCE(r.size_bytes,0)
	FROM works w LEFT JOIN LATERAL (
		SELECT version,size_bytes FROM releases WHERE work_slug=w.slug
		ORDER BY published_at DESC,id DESC LIMIT 1
	) r ON true WHERE w.published`

func scanWork(row pgx.Row) (Work, error) {
	var w Work
	err := row.Scan(&w.Slug, &w.WorkContent, &w.UpdatedAt, &w.Views, &w.Likes, &w.Downloads, &w.Version, &w.SizeBytes)
	if w.Gallery == nil {
		w.Gallery = []string{}
	}
	if w.Features == nil {
		w.Features = []string{}
	}
	if w.Instructions == nil {
		w.Instructions = []string{}
	}
	return w, err
}

func listWorks(ctx context.Context, db *pgxpool.Pool) ([]Work, error) {
	rows, err := db.Query(ctx, workSelect+" ORDER BY w.updated_at DESC,w.slug")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Work, error) { return scanWork(row) })
}

type detail struct {
	Work     Work      `json:"work"`
	Releases []Release `json:"releases"`
	Liked    bool      `json:"liked"`
}

func workDetail(ctx context.Context, db *pgxpool.Pool, slug, visitor string, countView bool) (detail, error) {
	var d detail
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if countView {
			tag, err := tx.Exec(ctx, "UPDATE works SET views=views+1 WHERE slug=$1 AND published", slug)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return pgx.ErrNoRows
			}
		}
		var err error
		d.Work, err = scanWork(tx.QueryRow(ctx, workSelect+" AND w.slug=$1", slug))
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id,version,published_at,size_bytes,notes,url FROM releases WHERE work_slug=$1 ORDER BY published_at DESC,id DESC`, slug)
		if err != nil {
			return err
		}
		d.Releases, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Release])
		if err != nil {
			return err
		}
		if visitor != "" {
			return tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM work_likes WHERE work_slug=$1 AND visitor=$2)", slug, visitor).Scan(&d.Liked)
		}
		return nil
	})
	return d, err
}

type SiteProfile struct {
	HeroDescription string `json:"heroDescription"`
	AuthorName      string `json:"authorName"`
	AuthorBio       string `json:"authorBio"`
	AuthorAvatar    string `json:"authorAvatar"`
	HeroImage       string `json:"heroImage"`
}

func readProfile(ctx context.Context, db *pgxpool.Pool) (SiteProfile, error) {
	var profile SiteProfile
	err := db.QueryRow(ctx, "SELECT content FROM site_profile WHERE id").Scan(&profile)
	return profile, err
}
