// Command fms is the single FMS binary: it serves the JSON API and the embedded
// PWA. main wires configuration, logging, telemetry, migrations, and the HTTP
// server; no business logic lives here.
package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/api"
	"github.com/lubosbabjak/fms/backend/internal/auth"
	"github.com/lubosbabjak/fms/backend/internal/config"
	"github.com/lubosbabjak/fms/backend/internal/control"
	"github.com/lubosbabjak/fms/backend/internal/crypto"
	"github.com/lubosbabjak/fms/backend/internal/logging"
	"github.com/lubosbabjak/fms/backend/internal/migrate"
	"github.com/lubosbabjak/fms/backend/internal/store"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
	"github.com/lubosbabjak/fms/backend/internal/telemetry"
	"github.com/lubosbabjak/fms/backend/internal/tenant"
	"github.com/lubosbabjak/fms/backend/internal/tximport"

	controlmigrate "github.com/lubosbabjak/fms/backend/internal/migrate/control"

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

	kek, err := crypto.DecodeMasterKey(cfg.MasterKey)
	if err != nil {
		return err
	}

	controlDB, err := openControlDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer controlDB.Close()

	applied, err := migrate.Apply(ctx, controlDB, controlmigrate.FS)
	if err != nil {
		return err
	}
	log.Info("control migrations applied", "labels.count", applied)

	tenants, err := tenant.NewManager(cfg.DataDir)
	if err != nil {
		return err
	}
	controlStore := control.NewStore(controlDB)
	authSvc := &auth.Service{
		Control: controlStore,
		Tenants: tenants,
		KEK:     kek,
		Argon: crypto.Argon2Params{
			MemoryKiB:   cfg.Argon2MemoryKiB,
			Iterations:  cfg.Argon2Iterations,
			Parallelism: cfg.Argon2Parallelism,
		},
		SessionTTL:          cfg.SessionTTL,
		IdleTimeout:         cfg.IdleTimeout,
		FirstUserIsOperator: cfg.FirstUserIsOperator,
		PasswordMinLength:   cfg.PasswordMinLength,
	}

	srv.ControlDB = controlDB
	srv.Control = controlStore
	srv.Tenants = tenants
	srv.Auth = authSvc
	srv.Sync = opsync.NewRegistry()
	srv.TxImports = tximport.NewService(cfg.DataDir, cfg.ImportMaxUploadBytes, cfg.ImportFileRetention, cfg.ImportHistoryRetention)
	srv.Sync.Register(store.ProductApplier{})
	srv.Sync.Register(store.TransactionApplier{})
	srv.Sync.Register(store.LoanTermApplier{})
	srv.Sync.Register(store.LoanRefixApplier{})
	srv.Sync.Register(store.SavingsGoalApplier{})
	srv.Sync.Register(store.SavingsGoalExpenseApplier{})

	srv.SetReady()

	sweepCtx, stopSweep := context.WithCancel(ctx)
	defer stopSweep()
	go runIdleSweep(sweepCtx, authSvc, cfg.IdleTimeout, log.Error)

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

// openControlDB opens (and creates) the control-plane SQLite DB in WAL mode.
func openControlDB(ctx context.Context, cfg *config.Config) (*sql.DB, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(cfg.DataDir, "control.db"))
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `PRAGMA journal_mode=WAL;`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys=ON;`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// runIdleSweep periodically deletes expired/idle sessions and re-encrypts idle
// tenant databases until ctx is cancelled.
func runIdleSweep(ctx context.Context, svc *auth.Service, interval time.Duration, logErr func(string, ...any)) {
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := svc.SweepExpired(ctx); err != nil {
				logErr("idle sweep", "error", err)
			}
		}
	}
}
