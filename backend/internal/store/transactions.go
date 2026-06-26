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
	ValueDate         sql.NullString `json:"-"`
	Direction         string         `json:"direction"`
	AmountCents       int64          `json:"amount_cents"`
	Currency          string         `json:"currency"`
	Status            string         `json:"status"`
	Counterparty      sql.NullString `json:"-"`
	CounterpartyIBAN  sql.NullString `json:"-"`
	Description       sql.NullString `json:"-"`
	FeeCents          int64          `json:"fee_cents"`
	BalanceCents      sql.NullInt64  `json:"-"`
	BankCategory      sql.NullString `json:"-"`
	BankTxType        sql.NullString `json:"-"`
	CategoryUUID      sql.NullString `json:"-"`
	TransferGroupUUID sql.NullString `json:"-"`
	ExternalRef       sql.NullString `json:"-"`
	DedupHash         sql.NullString `json:"-"`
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
	ValueDate         *string `json:"value_date"`
	Direction         *string `json:"direction"`
	AmountCents       *int64  `json:"amount_cents"`
	Currency          *string `json:"currency"`
	Status            *string `json:"status"`
	Counterparty      *string `json:"counterparty"`
	CounterpartyIBAN  *string `json:"counterparty_iban"`
	Description       *string `json:"description"`
	FeeCents          *int64  `json:"fee_cents"`
	BalanceCents      *int64  `json:"balance_cents"`
	BankCategory      *string `json:"bank_category"`
	BankTxType        *string `json:"bank_tx_type"`
	CategoryUUID      *string `json:"category_uuid"`
	TransferGroupUUID *string `json:"transfer_group_uuid"`
	ExternalRef       *string `json:"external_ref"`
	DedupHash         *string `json:"dedup_hash"`
	Source            *string `json:"source"`
	// Loan payment split (06-loans-and-mortgages §5.3); only valid on a
	// loan/mortgage product.
	LoanPrincipalCents *int64  `json:"loan_principal_cents"`
	LoanInterestCents  *int64  `json:"loan_interest_cents"`
	LoanPaymentType    *string `json:"loan_payment_type"`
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
	var productCurrency, productKind string
	var productDeleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT currency, kind, deleted FROM products WHERE uuid = ?`, productUUID).
		Scan(&productCurrency, &productKind, &productDeleted)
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
	source := strDeref(p.Source)
	if source == "" {
		source = "manual"
	}
	if source != "manual" && source != "import" {
		return opsync.Reject("source must be manual or import")
	}
	if p.AmountCents == nil || *p.AmountCents < 0 || (source != "import" && *p.AmountCents == 0) {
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
	if p.ValueDate != nil && *p.ValueDate != "" && !validRFC3339(*p.ValueDate) {
		return opsync.Reject("value_date must be an RFC3339 timestamp")
	}
	if err := validateLoanFields(productKind, direction, *p.AmountCents, p); err != nil {
		return err
	}

	_, err = ac.Tx.ExecContext(ctx,
		`INSERT INTO transactions
		   (uuid, product_uuid, booked_at, value_date, direction, amount_cents, currency, status,
		    counterparty, counterparty_iban, description, fee_cents, balance_cents,
		    bank_category, bank_tx_type, category_uuid, transfer_group_uuid, external_ref,
		    dedup_hash, source,
		    loan_principal_cents, loan_interest_cents, loan_payment_type)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(uuid) DO NOTHING`,
		uuid, productUUID, bookedAt, nullStr(p.ValueDate), direction, *p.AmountCents, currency, status,
		nullStr(p.Counterparty), nullStr(p.CounterpartyIBAN), nullStr(p.Description),
		fee, nullInt(p.BalanceCents), nullStr(p.BankCategory), nullStr(p.BankTxType),
		nullStr(p.CategoryUUID), nullStr(p.TransferGroupUUID), nullStr(p.ExternalRef),
		nullStr(p.DedupHash), source,
		nullInt(p.LoanPrincipalCents), nullInt(p.LoanInterestCents), nullStr(p.LoanPaymentType))
	return err
}

// validateLoanFields enforces the loan-payment split rules (§5.3): the fields
// are only valid on a loan/mortgage product, must be `out`, the
// principal+interest split must reconcile to the amount, and the type must be
// scheduled or extra. For non-loan products the fields must be absent.
func validateLoanFields(productKind, direction string, amount int64, p txPayload) error {
	isLoan := productKind == "loan" || productKind == "mortgage"
	present := p.LoanPrincipalCents != nil || p.LoanInterestCents != nil || p.LoanPaymentType != nil
	if !isLoan {
		if present {
			return opsync.Reject("loan fields are only valid on a loan or mortgage product")
		}
		return nil
	}
	if !present {
		return nil // a plain transaction on a loan product is allowed (e.g. drawdown)
	}
	if direction != "out" {
		return opsync.Reject("loan payments must have direction out")
	}
	if p.LoanPaymentType != nil && *p.LoanPaymentType != "scheduled" && *p.LoanPaymentType != "extra" {
		return opsync.Reject("loan_payment_type must be scheduled or extra")
	}
	if p.LoanPrincipalCents != nil && *p.LoanPrincipalCents < 0 {
		return opsync.Reject("loan_principal_cents must be non-negative")
	}
	if p.LoanInterestCents != nil && *p.LoanInterestCents < 0 {
		return opsync.Reject("loan_interest_cents must be non-negative")
	}
	if p.LoanPrincipalCents != nil && p.LoanInterestCents != nil &&
		*p.LoanPrincipalCents+*p.LoanInterestCents != amount {
		return opsync.Reject("loan principal + interest must equal amount_cents")
	}
	return nil
}

func applyTxUpdate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p txPayload) error {
	var existingProduct, existingCurrency, existingSource string
	var deleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT product_uuid, currency, source, deleted FROM transactions WHERE uuid = ?`, uuid).
		Scan(&existingProduct, &existingCurrency, &existingSource, &deleted)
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
	if p.AmountCents != nil && (*p.AmountCents < 0 || (existingSource != "import" && *p.AmountCents == 0)) {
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
	if p.ValueDate != nil && *p.ValueDate != "" && !validRFC3339(*p.ValueDate) {
		return opsync.Reject("value_date must be an RFC3339 timestamp")
	}
	if p.Source != nil && *p.Source != "manual" && *p.Source != "import" {
		return opsync.Reject("source must be manual or import")
	}
	if p.LoanPaymentType != nil && *p.LoanPaymentType != "scheduled" && *p.LoanPaymentType != "extra" {
		return opsync.Reject("loan_payment_type must be scheduled or extra")
	}
	if p.LoanPrincipalCents != nil && *p.LoanPrincipalCents < 0 {
		return opsync.Reject("loan_principal_cents must be non-negative")
	}
	if p.LoanInterestCents != nil && *p.LoanInterestCents < 0 {
		return opsync.Reject("loan_interest_cents must be non-negative")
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
	addStr("value_date", p.ValueDate)
	addStr("direction", p.Direction)
	addInt("amount_cents", p.AmountCents)
	addStr("status", p.Status)
	addStr("counterparty", p.Counterparty)
	addStr("counterparty_iban", p.CounterpartyIBAN)
	addStr("description", p.Description)
	addInt("fee_cents", p.FeeCents)
	addInt("balance_cents", p.BalanceCents)
	addStr("bank_category", p.BankCategory)
	addStr("bank_tx_type", p.BankTxType)
	addStr("category_uuid", p.CategoryUUID)
	addStr("transfer_group_uuid", p.TransferGroupUUID)
	addStr("external_ref", p.ExternalRef)
	addStr("dedup_hash", p.DedupHash)
	addStr("source", p.Source)
	addInt("loan_principal_cents", p.LoanPrincipalCents)
	addInt("loan_interest_cents", p.LoanInterestCents)
	addStr("loan_payment_type", p.LoanPaymentType)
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
	q := `SELECT uuid, product_uuid, booked_at, value_date, direction, amount_cents, currency, status,
	             counterparty, counterparty_iban, description, fee_cents, balance_cents,
	             bank_category, bank_tx_type, category_uuid, transfer_group_uuid, external_ref,
	             dedup_hash, source, deleted, created_at, updated_at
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
		`SELECT uuid, product_uuid, booked_at, value_date, direction, amount_cents, currency, status,
		        counterparty, counterparty_iban, description, fee_cents, balance_cents,
		        bank_category, bank_tx_type, category_uuid, transfer_group_uuid, external_ref,
		        dedup_hash, source, deleted, created_at, updated_at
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
	err := s.Scan(&t.UUID, &t.ProductUUID, &t.BookedAt, &t.ValueDate, &t.Direction, &t.AmountCents,
		&t.Currency, &t.Status, &t.Counterparty, &t.CounterpartyIBAN, &t.Description,
		&t.FeeCents, &t.BalanceCents, &t.BankCategory, &t.BankTxType, &t.CategoryUUID,
		&t.TransferGroupUUID, &t.ExternalRef, &t.DedupHash, &t.Source,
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
