// Command fms is the single FMS binary: it serves the JSON API and the embedded
// PWA. main wires configuration, logging, telemetry, migrations, and the HTTP
// server; no business logic lives here.
package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/api"
	"github.com/lubosbabjak/fms/backend/internal/config"
	"github.com/lubosbabjak/fms/backend/internal/logging"
	"github.com/lubosbabjak/fms/backend/internal/migrate"
	"github.com/lubosbabjak/fms/backend/internal/telemetry"

	_ "modernc.org/sqlite"
)

func main() {
	if err := run(); err != nil {
		// Logging may not be initialized yet; write to stderr and exit non-zero.
		_, _ = os.Stderr.WriteString("fatal: " + err.Error() + "\n")
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := logging.New(cfg.SlogLevel(), cfg.Env)
	if cfg.MasterKeyIsDevDefault {
		log.Warn("using insecure development master key; do not use in production")
	}
	log.Info("loaded master key")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTel, err := telemetry.Setup(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownTel(shutdownCtx); err != nil {
			log.Error("telemetry shutdown", "error", err)
		}
	}()

	srv := api.New(cfg, log)

	if err := applyControlMigrations(ctx, cfg, log); err != nil {
		return err
	}
	srv.SetReady()

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("http server listening", "labels.addr", cfg.HTTPAddr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Info("shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdownCtx)
}

// applyControlMigrations proves the migration runner works against the control
// DB. The control-plane schema itself is introduced by 02-auth-and-tenancy; here
// the runner operates on an empty migrations directory.
func applyControlMigrations(ctx context.Context, cfg *config.Config, log *slog.Logger) error {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	migrationsDir := filepath.Join(cfg.DataDir, "control-migrations")
	if err := os.MkdirAll(migrationsDir, 0o700); err != nil {
		return err
	}

	db, err := sql.Open("sqlite", "file:"+filepath.Join(cfg.DataDir, "control.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `PRAGMA journal_mode=WAL;`); err != nil {
		return err
	}

	applied, err := migrate.Apply(ctx, db, os.DirFS(migrationsDir))
	if err != nil {
		return err
	}
	log.Info("control migrations applied", "labels.count", applied)
	return nil
}
