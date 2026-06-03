// Package tenant manages the lifecycle of each user's encrypted SQLite database
// (Architecture §4.2, §5.2): decrypt-on-open, re-encrypt-on-close, with a single
// reference-counted handle shared by concurrent requests for the same tenant.
package tenant

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/crypto"
	"github.com/lubosbabjak/fms/backend/internal/migrate"

	tenantmigrate "github.com/lubosbabjak/fms/backend/internal/migrate/tenant"
)

// Handle is an open, decrypted tenant database. DB and DEK live only in memory.
type Handle struct {
	UserID   int64
	DB       *sql.DB
	DEK      []byte
	workPath string
}

type entry struct {
	handle   *Handle
	refcount int
	lastUsed time.Time
}

// Manager opens, caches and re-encrypts per-tenant databases.
type Manager struct {
	dataDir string
	workDir string
	now     func() time.Time

	mu   sync.Mutex
	open map[int64]*entry
}

// NewManager constructs a Manager rooted at dataDir. Encrypted tenant files live
// in <dataDir>/tenants and decrypted working copies in <dataDir>/work.
func NewManager(dataDir string) (*Manager, error) {
	m := &Manager{
		dataDir: dataDir,
		workDir: filepath.Join(dataDir, "work"),
		now:     time.Now,
		open:    make(map[int64]*entry),
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "tenants"), 0o700); err != nil {
		return nil, fmt.Errorf("creating tenants dir: %w", err)
	}
	if err := os.MkdirAll(m.workDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating work dir: %w", err)
	}
	return m, nil
}

func (m *Manager) encPath(userID int64) string {
	return filepath.Join(m.dataDir, "tenants", fmt.Sprintf("%d.db.enc", userID))
}

func (m *Manager) workPath(userID int64) string {
	return filepath.Join(m.workDir, fmt.Sprintf("%d.db", userID))
}

// CreateTenant creates a fresh, empty encrypted tenant DB for a new user. It is
// an error if one already exists.
func (m *Manager) CreateTenant(ctx context.Context, userID int64, dek []byte) error {
	enc := m.encPath(userID)
	if _, err := os.Stat(enc); err == nil {
		return fmt.Errorf("tenant %d already exists", userID)
	}

	work := m.workPath(userID)
	db, err := openTenantDB(ctx, work)
	if err != nil {
		return err
	}
	if _, err := migrate.Apply(ctx, db, tenantmigrate.FS); err != nil {
		_ = db.Close()
		_ = secureRemove(work)
		return fmt.Errorf("applying tenant migrations: %w", err)
	}
	if err := checkpoint(ctx, db); err != nil {
		_ = db.Close()
		_ = secureRemove(work)
		return err
	}
	if err := db.Close(); err != nil {
		_ = secureRemove(work)
		return fmt.Errorf("closing new tenant db: %w", err)
	}
	if err := crypto.EncryptFile(dek, work, enc); err != nil {
		_ = secureRemove(work)
		return fmt.Errorf("encrypting new tenant db: %w", err)
	}
	return secureRemove(work)
}

// Open returns a usable handle for the tenant, decrypting and applying tenant
// migrations on first open and incrementing the reference count thereafter.
func (m *Manager) Open(ctx context.Context, userID int64, dek []byte) (*Handle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if e, ok := m.open[userID]; ok {
		e.refcount++
		e.lastUsed = m.now()
		return e.handle, nil
	}

	work := m.workPath(userID)
	if err := crypto.DecryptFile(dek, m.encPath(userID), work); err != nil {
		return nil, fmt.Errorf("decrypting tenant %d: %w", userID, err)
	}

	db, err := openTenantDB(ctx, work)
	if err != nil {
		_ = secureRemove(work)
		return nil, err
	}
	if _, err := migrate.Apply(ctx, db, tenantmigrate.FS); err != nil {
		_ = db.Close()
		_ = secureRemove(work)
		return nil, fmt.Errorf("applying tenant migrations: %w", err)
	}

	h := &Handle{UserID: userID, DB: db, DEK: append([]byte(nil), dek...), workPath: work}
	m.open[userID] = &entry{handle: h, refcount: 1, lastUsed: m.now()}
	return h, nil
}

// Lookup returns the open handle for a tenant without changing its reference
// count, reporting whether one is currently open.
func (m *Manager) Lookup(userID int64) (*Handle, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.open[userID]; ok {
		e.lastUsed = m.now()
		return e.handle, true
	}
	return nil, false
}

// Release decrements the reference count; when it reaches zero the WAL is
// flushed, the DB closed, the working copy re-encrypted and the plaintext
// securely removed.
func (m *Manager) Release(ctx context.Context, userID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.open[userID]
	if !ok {
		return nil
	}
	e.refcount--
	if e.refcount > 0 {
		return nil
	}
	delete(m.open, userID)
	return m.closeEntry(ctx, userID, e)
}

// CloseIdle re-encrypts and closes any tenant whose last use is older than
// olderThan, regardless of reference count, so idle sessions don't keep
// plaintext databases on disk (Architecture §4.2).
func (m *Manager) CloseIdle(ctx context.Context, olderThan time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cutoff := m.now().Add(-olderThan)
	var firstErr error
	for userID, e := range m.open {
		if e.lastUsed.After(cutoff) {
			continue
		}
		delete(m.open, userID)
		if err := m.closeEntry(ctx, userID, e); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) closeEntry(ctx context.Context, userID int64, e *entry) error {
	if err := checkpoint(ctx, e.handle.DB); err != nil {
		_ = e.handle.DB.Close()
		return err
	}
	if err := e.handle.DB.Close(); err != nil {
		return fmt.Errorf("closing tenant %d: %w", userID, err)
	}
	if err := crypto.EncryptFile(e.handle.DEK, e.handle.workPath, m.encPath(userID)); err != nil {
		return fmt.Errorf("re-encrypting tenant %d: %w", userID, err)
	}
	for i := range e.handle.DEK {
		e.handle.DEK[i] = 0
	}
	return secureRemove(e.handle.workPath)
}

func openTenantDB(ctx context.Context, path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return nil, fmt.Errorf("opening tenant db: %w", err)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA journal_mode=WAL;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enabling WAL: %w", err)
	}
	return db, nil
}

func checkpoint(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE);`); err != nil {
		return fmt.Errorf("checkpointing WAL: %w", err)
	}
	return nil
}

// secureRemove removes the working DB file along with its WAL/SHM sidecars.
func secureRemove(path string) error {
	var firstErr error
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
