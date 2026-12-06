package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	baseURL := strings.TrimRight(os.Getenv("SITE_URL"), "/")
	if baseURL == "" {
		baseURL = "https://gt.aoe.top"
	}
	base, err := url.Parse(baseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.Path != "" || base.RawQuery != "" || base.Fragment != "" {
		return errors.New("SITE_URL must be an absolute http(s) origin")
	}
	boot, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	db, err := pgxpool.New(boot, os.Getenv("DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("opening PostgreSQL: %w", err)
	}
	defer db.Close()
	if err := migrate(boot, db); err != nil {
		return fmt.Errorf("initializing catalog: %w", err)
	}
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	webDir := os.Getenv("WEB_DIST")
	if webDir == "" {
		webDir = "web/dist"
	}
	site, err := siteRoutes(db, webDir, baseURL, os.Getenv("MCP_TOKEN"), os.Getenv("GITHUB_WEBHOOK_SECRET"), slog.Default())
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: site, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 90 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 90 * time.Second}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	slog.Info("serving GlossTrainer", "address", ln.Addr(), "management_enabled", os.Getenv("MCP_TOKEN") != "")
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(drain)
	}
}
