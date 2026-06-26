package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
)

// Product is the tenant-side product projection (05-products-and-ledger §3.2).
type Product struct {
	UUID                string         `json:"uuid"`
	Kind                string         `json:"kind"`
	Name                string         `json:"name"`
	BankCode            string         `json:"bank_code"`
	Currency            string         `json:"currency"`
	IBAN                sql.NullString `json:"-"`
	OpeningBalanceCents int64          `json:"opening_balance_cents"`
	CreditLimitCents    sql.NullInt64  `json:"-"`
	StatementDay        sql.NullInt64  `json:"-"`
	DueDay              sql.NullInt64  `json:"-"`
	Deleted             bool           `json:"deleted"`
	CreatedAt           string         `json:"created_at"`
	UpdatedAt           string         `json:"updated_at"`
}

// ProductApplier validates and projects `product` ops.
type ProductApplier struct{}

// Kind returns the entity kind this applier owns.
func (ProductApplier) Kind() string { return "product" }

type productPayload struct {
	Kind                *string `json:"kind"`
	Name                *string `json:"name"`
	BankCode            *string `json:"bank_code"`
	Currency            *string `json:"currency"`
	IBAN                *string `json:"iban"`
	OpeningBalanceCents *int64  `json:"opening_balance_cents"`
	CreditLimitCents    *int64  `json:"credit_limit_cents"`
	StatementDay        *int64  `json:"statement_day"`
	DueDay              *int64  `json:"due_day"`
}

// Apply validates product invariants and mutates the projection.
func (ProductApplier) Apply(ctx context.Context, ac opsync.ApplyCtx, op opsync.Op) error {
	switch op.OpType {
	case opsync.OpDelete:
		_, err := ac.Tx.ExecContext(ctx,
			`UPDATE products SET deleted = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE uuid = ?`,
			op.EntityUUID)
		return err
	case opsync.OpCreate, opsync.OpUpdate:
		var p productPayload
		if len(op.Payload) > 0 {
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return opsync.Reject("invalid product payload")
			}
		}
		if op.OpType == opsync.OpCreate {
			return applyProductCreate(ctx, ac, op.EntityUUID, p)
		}
		return applyProductUpdate(ctx, ac, op.EntityUUID, p)
	default:
		return opsync.Reject("unknown op_type")
	}
}

func applyProductCreate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p productPayload) error {
	kind := strings.TrimSpace(strDeref(p.Kind))
	if !validProductKind(kind) {
		return opsync.Reject("kind must be current, credit_card, loan, mortgage or savings")
	}
	name := strings.TrimSpace(strDeref(p.Name))
	if name == "" {
		return opsync.Reject("name is required")
	}
	bankCode := strDeref(p.BankCode)
	if kind == "mortgage" {
		bankCode = strings.TrimSpace(bankCode)
		if bankCode == "" {
			return opsync.Reject("bank name is required")
		}
	} else if !bankExists(ctx, ac, bankCode) {
		return opsync.Reject("unknown bank_code")
	}
	currency := strings.ToUpper(strDeref(p.Currency))
	if !validCurrency(currency) {
		return opsync.Reject("currency must be a 3-letter ISO-4217 code")
	}
	if kind == "credit_card" {
		if p.StatementDay != nil && !validDayOfMonth(*p.StatementDay) {
			return opsync.Reject("statement_day must be between 1 and 28")
		}
		if p.DueDay != nil && !validDayOfMonth(*p.DueDay) {
			return opsync.Reject("due_day must be between 1 and 28")
		}
		if p.CreditLimitCents != nil && *p.CreditLimitCents < 0 {
			return opsync.Reject("credit_limit_cents must be non-negative")
		}
	} else if hasCreditCardFields(p) {
		return opsync.Reject("credit-card fields are only valid on credit_card products")
	}

	_, err := ac.Tx.ExecContext(ctx,
		`INSERT INTO products
		   (uuid, kind, name, bank_code, currency, iban, opening_balance_cents,
		    credit_limit_cents, statement_day, due_day)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(uuid) DO NOTHING`,
		uuid, kind, name, bankCode, currency, nullStr(p.IBAN), int64Deref(p.OpeningBalanceCents),
		nullInt(p.CreditLimitCents), nullInt(p.StatementDay), nullInt(p.DueDay))
	return err
}

func applyProductUpdate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p productPayload) error {
	var existingKind, existingCurrency string
	var deleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT kind, currency, deleted FROM products WHERE uuid = ?`, uuid).
		Scan(&existingKind, &existingCurrency, &deleted)
	if err == sql.ErrNoRows {
		return opsync.Reject("product not found")
	}
	if err != nil {
		return err
	}
	if deleted == 1 {
		return nil // tombstoned: a late update cannot resurrect it
	}
	if p.Kind != nil && *p.Kind != existingKind {
		return opsync.Reject("kind is immutable")
	}
	if p.Currency != nil && strings.ToUpper(*p.Currency) != existingCurrency {
		return opsync.Reject("currency is immutable")
	}
	if p.Name != nil && strings.TrimSpace(*p.Name) == "" {
		return opsync.Reject("name is required")
	}
	if p.StatementDay != nil && !validDayOfMonth(*p.StatementDay) {
		return opsync.Reject("statement_day must be between 1 and 28")
	}
	if p.DueDay != nil && !validDayOfMonth(*p.DueDay) {
		return opsync.Reject("due_day must be between 1 and 28")
	}
	if p.CreditLimitCents != nil && *p.CreditLimitCents < 0 {
		return opsync.Reject("credit_limit_cents must be non-negative")
	}
	if existingKind != "credit_card" && hasCreditCardFields(p) {
		return opsync.Reject("credit-card fields are only valid on credit_card products")
	}

	sets := []string{}
	args := []any{}
	if p.Name != nil {
		sets = append(sets, "name = ?")
		args = append(args, strings.TrimSpace(*p.Name))
	}
	if p.BankCode != nil {
		bankCode := *p.BankCode
		if existingKind == "mortgage" {
			bankCode = strings.TrimSpace(bankCode)
			if bankCode == "" {
				return opsync.Reject("bank name is required")
			}
		} else if !bankExists(ctx, ac, bankCode) {
			return opsync.Reject("unknown bank_code")
		}
		sets = append(sets, "bank_code = ?")
		args = append(args, bankCode)
	}
	if p.IBAN != nil {
		sets = append(sets, "iban = ?")
		args = append(args, *p.IBAN)
	}
	if p.OpeningBalanceCents != nil {
		sets = append(sets, "opening_balance_cents = ?")
		args = append(args, *p.OpeningBalanceCents)
	}
	if p.CreditLimitCents != nil {
		sets = append(sets, "credit_limit_cents = ?")
		args = append(args, *p.CreditLimitCents)
	}
	if p.StatementDay != nil {
		sets = append(sets, "statement_day = ?")
		args = append(args, *p.StatementDay)
	}
	if p.DueDay != nil {
		sets = append(sets, "due_day = ?")
		args = append(args, *p.DueDay)
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')")
	args = append(args, uuid)

	_, err = ac.Tx.ExecContext(ctx,
		`UPDATE products SET `+strings.Join(sets, ", ")+` WHERE uuid = ?`, args...)
	return err
}

// ListProducts returns products, excluding tombstoned rows unless includeDeleted.
func (s *Store) ListProducts(ctx context.Context, includeDeleted bool) ([]Product, error) {
	q := `SELECT uuid, kind, name, bank_code, currency, iban, opening_balance_cents,
	             credit_limit_cents, statement_day, due_day, deleted, created_at, updated_at
	      FROM products`
	if !includeDeleted {
		q += ` WHERE deleted = 0`
	}
	q += ` ORDER BY created_at`

	rows, err := s.DB.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var products []Product
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		products = append(products, p)
	}
	return products, rows.Err()
}

// GetProduct returns a single product by uuid, or ErrNotFound.
func (s *Store) GetProduct(ctx context.Context, uuid string) (Product, error) {
	row := s.DB.QueryRowContext(ctx,
		`SELECT uuid, kind, name, bank_code, currency, iban, opening_balance_cents,
		        credit_limit_cents, statement_day, due_day, deleted, created_at, updated_at
		 FROM products WHERE uuid = ?`, uuid)
	p, err := scanProduct(row)
	if err == sql.ErrNoRows {
		return Product{}, ErrNotFound
	}
	return p, err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanProduct(s scanner) (Product, error) {
	var p Product
	var deleted int
	err := s.Scan(&p.UUID, &p.Kind, &p.Name, &p.BankCode, &p.Currency, &p.IBAN,
		&p.OpeningBalanceCents, &p.CreditLimitCents, &p.StatementDay, &p.DueDay,
		&deleted, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return Product{}, err
	}
	p.Deleted = deleted == 1
	return p, nil
}

func bankExists(ctx context.Context, ac opsync.ApplyCtx, code string) bool {
	var n int
	err := ac.Tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM banks WHERE code = ?`, code).Scan(&n)
	return err == nil && n > 0
}

func validCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for _, r := range c {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func validDayOfMonth(d int64) bool { return d >= 1 && d <= 28 }

// validProductKind reports whether kind is a known product kind. Loan/mortgage
// kinds are added by 06-loans-and-mortgages; their terms live in loan_terms.
func validProductKind(kind string) bool {
	switch kind {
	case "current", "credit_card", "loan", "mortgage", "savings":
		return true
	default:
		return false
	}
}

func hasCreditCardFields(p productPayload) bool {
	return p.CreditLimitCents != nil || p.StatementDay != nil || p.DueDay != nil
}

func strDeref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func int64Deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func nullStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
