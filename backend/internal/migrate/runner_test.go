package migrate

import (
	"context"
	"database/sql"
	"testing"
	"testing/fstest"

	_ "modernc.org/sqlite"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/test.db")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestApplyOrderedAndIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	files := fstest.MapFS{
		"000002_second.up.sql":  {Data: []byte(`CREATE TABLE b (id INTEGER PRIMARY KEY);`)},
		"000001_first.up.sql":   {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY);`)},
		"000001_first.down.sql": {Data: []byte(`DROP TABLE a;`)},
	}

	applied, err := Apply(ctx, db, files)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if applied != 2 {
		t.Fatalf("applied: got %d want 2", applied)
	}

	for _, table := range []string{"a", "b"} {
		var name string
		if err := db.QueryRowContext(ctx,
			`SELECT name FROM sqlite_master WHERE type='table' AND name = ?`, table,
		).Scan(&name); err != nil {
			t.Fatalf("expected table %q to exist: %v", table, err)
		}
	}

	applied, err = Apply(ctx, db, files)
	if err != nil {
		t.Fatalf("Apply (re-run): %v", err)
	}
	if applied != 0 {
		t.Fatalf("re-run applied: got %d want 0", applied)
	}
}

func TestApplyFailingMigrationRecordsNoVersion(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	files := fstest.MapFS{
		"000001_bad.up.sql": {Data: []byte(`THIS IS NOT SQL;`)},
	}

	if _, err := Apply(ctx, db, files); err == nil {
		t.Fatalf("Apply: got nil error, want failure")
	}

	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if count != 0 {
		t.Fatalf("recorded versions: got %d want 0", count)
	}
}
