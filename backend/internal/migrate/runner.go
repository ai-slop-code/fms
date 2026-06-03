// Package migrate provides a generic, tier-agnostic SQL migration runner. The
// schemas themselves live in later specs under internal/migrate/{control,tenant}.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// Apply runs every *.up.sql migration found in files, in ascending order of the
// leading numeric prefix, that has not yet been recorded. Each file runs in its
// own transaction; a failure aborts that file and returns an error without
// recording a version. .down.sql files are never applied automatically.
func Apply(ctx context.Context, db *sql.DB, files fs.FS) (applied int, err error) {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return 0, fmt.Errorf("creating schema_migrations: %w", err)
	}

	names, err := fs.Glob(files, "*.up.sql")
	if err != nil {
		return 0, fmt.Errorf("listing migrations: %w", err)
	}
	sort.Slice(names, func(i, j int) bool {
		return version(names[i]) < version(names[j])
	})

	for _, name := range names {
		v := version(name)

		var exists int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, v,
		).Scan(&exists); err != nil {
			return applied, fmt.Errorf("checking migration %s: %w", v, err)
		}
		if exists > 0 {
			continue
		}

		content, err := fs.ReadFile(files, name)
		if err != nil {
			return applied, fmt.Errorf("reading migration %s: %w", name, err)
		}

		if err := applyOne(ctx, db, v, string(content)); err != nil {
			return applied, fmt.Errorf("applying migration %s: %w", name, err)
		}
		applied++
	}

	return applied, nil
}

func applyOne(ctx context.Context, db *sql.DB, version, sqlText string) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	if _, err := tx.ExecContext(ctx, sqlText); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, applied_at) VALUES (?, strftime('%Y-%m-%dT%H:%M:%SZ','now'))`,
		version,
	); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

// version extracts the leading numeric prefix (NNNNNN) of a migration filename.
func version(name string) string {
	base := name
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	end := 0
	for end < len(base) && base[end] >= '0' && base[end] <= '9' {
		end++
	}
	return base[:end]
}
