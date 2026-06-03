// Package testutil provides shared test fixtures: a migrated control DB and a
// ready-to-use auth stack backed by a temp data directory. No store mocks —
// tests exercise real SQLite and real encryption (house rule §2.5).
package testutil

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/auth"
	"github.com/lubosbabjak/fms/backend/internal/control"
	"github.com/lubosbabjak/fms/backend/internal/crypto"
	"github.com/lubosbabjak/fms/backend/internal/migrate"
	"github.com/lubosbabjak/fms/backend/internal/tenant"

	controlmigrate "github.com/lubosbabjak/fms/backend/internal/migrate/control"

	_ "modernc.org/sqlite"
)

// FastArgon is a deliberately cheap Argon2id cost for fast tests only.
var FastArgon = crypto.Argon2Params{MemoryKiB: 8, Iterations: 1, Parallelism: 1}

// TestKEK is a fixed 32-byte master key for tests.
var TestKEK = []byte("0123456789abcdef0123456789abcdef")

// OpenControlTestDB returns a fresh, migrated control DB backed by a temp file.
func OpenControlTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "control.db"))
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`PRAGMA journal_mode=WAL;`); err != nil {
		t.Fatalf("enable WAL: %v", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=ON;`); err != nil {
		t.Fatalf("enable foreign keys: %v", err)
	}
	if _, err := migrate.Apply(context.Background(), db, controlmigrate.FS); err != nil {
		t.Fatalf("apply control migrations: %v", err)
	}
	return db
}

// NewAuthStack builds a control store, tenant manager and auth service rooted at
// a fresh temp data dir, ready for handler and service tests.
func NewAuthStack(t *testing.T) (*control.Store, *tenant.Manager, *auth.Service) {
	t.Helper()
	db := OpenControlTestDB(t)
	store := control.NewStore(db)

	tenants, err := tenant.NewManager(t.TempDir())
	if err != nil {
		t.Fatalf("new tenant manager: %v", err)
	}

	svc := &auth.Service{
		Control:             store,
		Tenants:             tenants,
		KEK:                 TestKEK,
		Argon:               FastArgon,
		SessionTTL:          720 * time.Hour,
		IdleTimeout:         15 * time.Minute,
		FirstUserIsOperator: true,
		PasswordMinLength:   10,
	}
	return store, tenants, svc
}
