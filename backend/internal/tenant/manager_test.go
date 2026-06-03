package tenant_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/crypto"
	"github.com/lubosbabjak/fms/backend/internal/tenant"

	_ "modernc.org/sqlite"
)

func newManager(t *testing.T) (*tenant.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	m, err := tenant.NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return m, dir
}

func TestCreateOpenReleaseRoundTrip(t *testing.T) {
	ctx := context.Background()
	m, dir := newManager(t)
	dek, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}

	if err := m.CreateTenant(ctx, 1, dek); err != nil {
		t.Fatalf("CreateTenant: %v", err)
	}
	enc := filepath.Join(dir, "tenants", "1.db.enc")
	if _, err := os.Stat(enc); err != nil {
		t.Fatalf("encrypted tenant file missing: %v", err)
	}

	h, err := m.Open(ctx, 1, dek)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// The baseline tenant migration is applied and usable.
	if _, err := h.DB.ExecContext(ctx,
		`INSERT INTO tenant_meta (key, value) VALUES ('greeting', 'hello')`); err != nil {
		t.Fatalf("insert tenant data: %v", err)
	}

	work := filepath.Join(dir, "work", "1.db")
	if _, err := os.Stat(work); err != nil {
		t.Fatalf("expected plaintext working file while open: %v", err)
	}

	if err := m.Release(ctx, 1); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatalf("plaintext working file not removed after release: %v", err)
	}

	// Re-open and confirm the persisted data survived re-encryption.
	h2, err := m.Open(ctx, 1, dek)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	var value string
	if err := h2.DB.QueryRowContext(ctx,
		`SELECT value FROM tenant_meta WHERE key = 'greeting'`).Scan(&value); err != nil {
		t.Fatalf("read persisted data: %v", err)
	}
	if value != "hello" {
		t.Fatalf("persisted value: got %q want hello", value)
	}
	if err := m.Release(ctx, 1); err != nil {
		t.Fatalf("Release (2): %v", err)
	}
}

func TestRefcountKeepsSingleHandle(t *testing.T) {
	ctx := context.Background()
	m, _ := newManager(t)
	dek, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	if err := m.CreateTenant(ctx, 7, dek); err != nil {
		t.Fatalf("CreateTenant: %v", err)
	}

	h1, err := m.Open(ctx, 7, dek)
	if err != nil {
		t.Fatalf("Open 1: %v", err)
	}
	h2, err := m.Open(ctx, 7, dek)
	if err != nil {
		t.Fatalf("Open 2: %v", err)
	}
	if h1 != h2 {
		t.Fatalf("expected the same shared handle for concurrent opens")
	}

	// First release leaves the handle open (refcount 2 -> 1).
	if err := m.Release(ctx, 7); err != nil {
		t.Fatalf("Release 1: %v", err)
	}
	if _, ok := m.Lookup(7); !ok {
		t.Fatalf("handle closed too early; expected it to stay open")
	}

	// Second release closes it (refcount 1 -> 0).
	if err := m.Release(ctx, 7); err != nil {
		t.Fatalf("Release 2: %v", err)
	}
	if _, ok := m.Lookup(7); ok {
		t.Fatalf("handle still open after final release")
	}
}
