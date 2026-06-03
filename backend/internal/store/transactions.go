package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
)

// Transaction is the tenant-side transaction projection (05 §3.3).
type Transaction struct {
	UUID              string         `json:"uuid"`
	ProductUUID       string         `json:"product_uuid"`
	BookedAt          string         `json:"booked_at"`
	Direction         string         `json:"direction"`
	AmountCents       int64          `json:"amount_cents"`
	Currency          string         `json:"currency"`
	Status            string         `json:"status"`
	Counterparty      sql.NullString `json:"-"`
	CounterpartyIBAN  sql.NullString `json:"-"`
	Description       sql.NullString `json:"-"`
	FeeCents          int64          `json:"fee_cents"`
	BalanceCents      sql.NullInt64  `json:"-"`
	CategoryUUID      sql.NullString `json:"-"`
	TransferGroupUUID sql.NullString `json:"-"`
	Source            string         `json:"source"`
	Deleted           bool           `json:"deleted"`
	CreatedAt         string         `json:"created_at"`
	UpdatedAt         string         `json:"updated_at"`
}

// TxFilter narrows a ListTransactions query. Zero values mean "no filter".
type TxFilter struct {
	Direction string // 'in' | 'out'
	Status    string // 'posted' | 'pending' | 'reverted'
}

// TransactionApplier validates and projects `transaction` ops.
type TransactionApplier struct{}

// Kind returns the entity kind this applier owns.
func (TransactionApplier) Kind() string { return "transaction" }

type txPayload struct {
	ProductUUID       *string `json:"product_uuid"`
	BookedAt          *string `json:"booked_at"`
	Direction         *string `json:"direction"`
	AmountCents       *int64  `json:"amount_cents"`
	Currency          *string `json:"currency"`
	Status            *string `json:"status"`
	Counterparty      *string `json:"counterparty"`
	CounterpartyIBAN  *string `json:"counterparty_iban"`
	Description       *string `json:"description"`
	FeeCents          *int64  `json:"fee_cents"`
	BalanceCents      *int64  `json:"balance_cents"`
	CategoryUUID      *string `json:"category_uuid"`
	TransferGroupUUID *string `json:"transfer_group_uuid"`
}

// Apply validates transaction invariants and mutates the projection.
func (TransactionApplier) Apply(ctx context.Context, ac opsync.ApplyCtx, op opsync.Op) error {
	switch op.OpType {
	case opsync.OpDelete:
		_, err := ac.Tx.ExecContext(ctx,
			`UPDATE transactions SET deleted = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE uuid = ?`,
			op.EntityUUID)
		return err
	case opsync.OpCreate, opsync.OpUpdate:
		var p txPayload
		if len(op.Payload) > 0 {
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return opsync.Reject("invalid transaction payload")
			}
		}
		if op.OpType == opsync.OpCreate {
			return applyTxCreate(ctx, ac, op.EntityUUID, p)
		}
		return applyTxUpdate(ctx, ac, op.EntityUUID, p)
	default:
		return opsync.Reject("unknown op_type")
	}
}

func applyTxCreate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p txPayload) error {
	productUUID := strDeref(p.ProductUUID)
	var productCurrency string
	var productDeleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT currency, deleted FROM products WHERE uuid = ?`, productUUID).
		Scan(&productCurrency, &productDeleted)
	if err == sql.ErrNoRows {
		return opsync.Reject("unknown product_uuid")
	}
	if err != nil {
		return err
	}
	if productDeleted == 1 {
		return opsync.Reject("product is deleted")
	}

	direction := strDeref(p.Direction)
	if direction != "in" && direction != "out" {
		return opsync.Reject("direction must be in or out")
	}
	if p.AmountCents == nil || *p.AmountCents <= 0 {
		return opsync.Reject("amount_cents must be greater than 0")
	}
	fee := int64Deref(p.FeeCents)
	if fee < 0 {
		return opsync.Reject("fee_cents must be non-negative")
	}
	currency := strings.ToUpper(strDeref(p.Currency))
	if currency != productCurrency {
		return opsync.Reject("currency must match the product currency")
	}
	status := strDeref(p.Status)
	if status == "" {
		status = "posted"
	}
	if !validTxStatus(status) {
		return opsync.Reject("status must be posted, pending or reverted")
	}
	bookedAt := strDeref(p.BookedAt)
	if !validRFC3339(bookedAt) {
		return opsync.Reject("booked_at must be an RFC3339 timestamp")
	}

	_, err = ac.Tx.ExecContext(ctx,
		`INSERT INTO transactions
		   (uuid, product_uuid, booked_at, direction, amount_cents, currency, status,
		    counterparty, counterparty_iban, description, fee_cents, balance_cents,
		    category_uuid, transfer_group_uuid, source)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'manual')
		 ON CONFLICT(uuid) DO NOTHING`,
		uuid, productUUID, bookedAt, direction, *p.AmountCents, currency, status,
		nullStr(p.Counterparty), nullStr(p.CounterpartyIBAN), nullStr(p.Description),
		fee, nullInt(p.BalanceCents), nullStr(p.CategoryUUID), nullStr(p.TransferGroupUUID))
	return err
}

func applyTxUpdate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p txPayload) error {
	var existingProduct, existingCurrency string
	var deleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT product_uuid, currency, deleted FROM transactions WHERE uuid = ?`, uuid).
		Scan(&existingProduct, &existingCurrency, &deleted)
	if err == sql.ErrNoRows {
		return opsync.Reject("transaction not found")
	}
	if err != nil {
		return err
	}
	if deleted == 1 {
		return nil // tombstoned: a late update cannot resurrect it
	}
	if p.ProductUUID != nil && *p.ProductUUID != existingProduct {
		return opsync.Reject("product_uuid is immutable")
	}
	if p.Currency != nil && strings.ToUpper(*p.Currency) != existingCurrency {
		return opsync.Reject("currency is immutable")
	}
	if p.Direction != nil && *p.Direction != "in" && *p.Direction != "out" {
		return opsync.Reject("direction must be in or out")
	}
	if p.AmountCents != nil && *p.AmountCents <= 0 {
		return opsync.Reject("amount_cents must be greater than 0")
	}
	if p.FeeCents != nil && *p.FeeCents < 0 {
		return opsync.Reject("fee_cents must be non-negative")
	}
	if p.Status != nil && !validTxStatus(*p.Status) {
		return opsync.Reject("status must be posted, pending or reverted")
	}
	if p.BookedAt != nil && !validRFC3339(*p.BookedAt) {
		return opsync.Reject("booked_at must be an RFC3339 timestamp")
	}

	sets := []string{}
	args := []any{}
	addStr := func(col string, v *string) {
		if v != nil {
			sets = append(sets, col+" = ?")
			args = append(args, *v)
		}
	}
	addInt := func(col string, v *int64) {
		if v != nil {
			sets = append(sets, col+" = ?")
			args = append(args, *v)
		}
	}
	addStr("booked_at", p.BookedAt)
	addStr("direction", p.Direction)
	addInt("amount_cents", p.AmountCents)
	addStr("status", p.Status)
	addStr("counterparty", p.Counterparty)
	addStr("counterparty_iban", p.CounterpartyIBAN)
	addStr("description", p.Description)
	addInt("fee_cents", p.FeeCents)
	addInt("balance_cents", p.BalanceCents)
	addStr("category_uuid", p.CategoryUUID)
	addStr("transfer_group_uuid", p.TransferGroupUUID)
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')")
	args = append(args, uuid)

	_, err = ac.Tx.ExecContext(ctx,
		`UPDATE transactions SET `+strings.Join(sets, ", ")+` WHERE uuid = ?`, args...)
	return err
}

// ListTransactions returns a product's non-deleted transactions newest-first,
// optionally narrowed by filter.
func (s *Store) ListTransactions(ctx context.Context, productUUID string, f TxFilter) ([]Transaction, error) {
	q := `SELECT uuid, product_uuid, booked_at, direction, amount_cents, currency, status,
	             counterparty, counterparty_iban, description, fee_cents, balance_cents,
	             category_uuid, transfer_group_uuid, source, deleted, created_at, updated_at
	      FROM transactions
	      WHERE product_uuid = ? AND deleted = 0`
	args := []any{productUUID}
	if f.Direction != "" {
		q += ` AND direction = ?`
		args = append(args, f.Direction)
	}
	if f.Status != "" {
		q += ` AND status = ?`
		args = append(args, f.Status)
	}
	q += ` ORDER BY booked_at DESC, id DESC`

	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var txs []Transaction
	for rows.Next() {
		t, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		txs = append(txs, t)
	}
	return txs, rows.Err()
}

// GetTransaction returns a single transaction by uuid, or ErrNotFound.
func (s *Store) GetTransaction(ctx context.Context, uuid string) (Transaction, error) {
	row := s.DB.QueryRowContext(ctx,
		`SELECT uuid, product_uuid, booked_at, direction, amount_cents, currency, status,
		        counterparty, counterparty_iban, description, fee_cents, balance_cents,
		        category_uuid, transfer_group_uuid, source, deleted, created_at, updated_at
		 FROM transactions WHERE uuid = ?`, uuid)
	t, err := scanTransaction(row)
	if err == sql.ErrNoRows {
		return Transaction{}, ErrNotFound
	}
	return t, err
}

func scanTransaction(s scanner) (Transaction, error) {
	var t Transaction
	var deleted int
	err := s.Scan(&t.UUID, &t.ProductUUID, &t.BookedAt, &t.Direction, &t.AmountCents,
		&t.Currency, &t.Status, &t.Counterparty, &t.CounterpartyIBAN, &t.Description,
		&t.FeeCents, &t.BalanceCents, &t.CategoryUUID, &t.TransferGroupUUID, &t.Source,
		&deleted, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return Transaction{}, err
	}
	t.Deleted = deleted == 1
	return t, nil
}

func validTxStatus(s string) bool {
	return s == "posted" || s == "pending" || s == "reverted"
}

func validRFC3339(s string) bool {
	if s == "" {
		return false
	}
	_, err := time.Parse(time.RFC3339, s)
	return err == nil
}
