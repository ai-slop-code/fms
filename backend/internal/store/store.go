// Package store holds the tenant-side projection: typed read models plus the
// sync appliers that validate and project `product` and `transaction` ops
// (05-products-and-ledger §4). Appliers carry no HTTP concerns; reads return
// rich structs for tests and future online-only features (import, statistics).
package store

import (
	"context"
	"database/sql"
	"errors"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("store: not found")

// Store is a thin wrapper over an open tenant *sql.DB used for typed reads.
type Store struct {
	DB *sql.DB
}

// NewStore returns a Store backed by the given tenant DB.
func NewStore(db *sql.DB) *Store { return &Store{DB: db} }

// Bank is a row of the read-only bank registry.
type Bank struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Country string `json:"country"`
}

// ListBanks returns the seeded bank registry ordered by name.
func (s *Store) ListBanks(ctx context.Context) ([]Bank, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT code, name, country FROM banks ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var banks []Bank
	for rows.Next() {
		var b Bank
		if err := rows.Scan(&b.Code, &b.Name, &b.Country); err != nil {
			return nil, err
		}
		banks = append(banks, b)
	}
	return banks, rows.Err()
}
