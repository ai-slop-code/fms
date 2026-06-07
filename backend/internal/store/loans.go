package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
)

// LoanTerm is the tenant-side projection of a loan/mortgage's terms
// (06-loans-and-mortgages §3). One per loan/mortgage product.
type LoanTerm struct {
	UUID           string        `json:"uuid"`
	ProductUUID    string        `json:"product_uuid"`
	PrincipalCents int64         `json:"principal_cents"`
	AnnualRateBps  sql.NullInt64 `json:"-"`
	TermMonths     int           `json:"term_months"`
	StartDate      string        `json:"start_date"`
	Amortization   string        `json:"amortization"`
	PaymentDay     sql.NullInt64 `json:"-"`
	PropertyUUID   sql.NullString `json:"-"`
	Deleted        bool          `json:"deleted"`
	CreatedAt      string        `json:"created_at"`
	UpdatedAt      string        `json:"updated_at"`
}

// RefixPeriod is a mortgage interest-rate window (06-loans-and-mortgages §3).
type RefixPeriod struct {
	UUID          string `json:"uuid"`
	ProductUUID   string `json:"product_uuid"`
	FromDate      string `json:"from_date"`
	ToDate        string `json:"to_date"`
	AnnualRateBps int    `json:"annual_rate_bps"`
	Deleted       bool   `json:"deleted"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// LoanTermApplier validates and projects `loan_term` ops.
type LoanTermApplier struct{}

// Kind returns the entity kind this applier owns.
func (LoanTermApplier) Kind() string { return "loan_term" }

type loanTermPayload struct {
	ProductUUID    *string `json:"product_uuid"`
	PrincipalCents *int64  `json:"principal_cents"`
	AnnualRateBps  *int64  `json:"annual_rate_bps"`
	TermMonths     *int64  `json:"term_months"`
	StartDate      *string `json:"start_date"`
	Amortization   *string `json:"amortization"`
	PaymentDay     *int64  `json:"payment_day"`
	PropertyUUID   *string `json:"property_uuid"`
}

// Apply validates loan-term invariants and mutates the projection.
func (LoanTermApplier) Apply(ctx context.Context, ac opsync.ApplyCtx, op opsync.Op) error {
	switch op.OpType {
	case opsync.OpDelete:
		_, err := ac.Tx.ExecContext(ctx,
			`UPDATE loan_terms SET deleted = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE uuid = ?`,
			op.EntityUUID)
		return err
	case opsync.OpCreate, opsync.OpUpdate:
		var p loanTermPayload
		if len(op.Payload) > 0 {
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return opsync.Reject("invalid loan_term payload")
			}
		}
		if op.OpType == opsync.OpCreate {
			return applyLoanTermCreate(ctx, ac, op.EntityUUID, p)
		}
		return applyLoanTermUpdate(ctx, ac, op.EntityUUID, p)
	default:
		return opsync.Reject("unknown op_type")
	}
}

func applyLoanTermCreate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p loanTermPayload) error {
	productUUID := strDeref(p.ProductUUID)
	kind, ok := productKind(ctx, ac, productUUID)
	if !ok {
		return opsync.Reject("unknown product_uuid")
	}
	if kind != "loan" && kind != "mortgage" {
		return opsync.Reject("loan_term requires a loan or mortgage product")
	}
	var existing int
	if err := ac.Tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM loan_terms WHERE product_uuid = ? AND deleted = 0`, productUUID).
		Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return opsync.Reject("a loan_term already exists for this product")
	}
	if p.PrincipalCents == nil || *p.PrincipalCents <= 0 {
		return opsync.Reject("principal_cents must be greater than 0")
	}
	if p.TermMonths == nil || *p.TermMonths <= 0 {
		return opsync.Reject("term_months must be greater than 0")
	}
	amortization := strDeref(p.Amortization)
	if amortization == "" {
		amortization = "annuity"
	}
	if !validAmortization(amortization) {
		return opsync.Reject("amortization must be annuity or linear")
	}
	if p.PaymentDay != nil && !validDayOfMonth(*p.PaymentDay) {
		return opsync.Reject("payment_day must be between 1 and 28")
	}
	if p.AnnualRateBps != nil && *p.AnnualRateBps < 0 {
		return opsync.Reject("annual_rate_bps must be non-negative")
	}
	startDate := strDeref(p.StartDate)
	if strings.TrimSpace(startDate) == "" {
		return opsync.Reject("start_date is required")
	}

	_, err := ac.Tx.ExecContext(ctx,
		`INSERT INTO loan_terms
		   (uuid, product_uuid, principal_cents, annual_rate_bps, term_months,
		    start_date, amortization, payment_day, property_uuid)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(uuid) DO NOTHING`,
		uuid, productUUID, *p.PrincipalCents, nullInt(p.AnnualRateBps), *p.TermMonths,
		startDate, amortization, nullInt(p.PaymentDay), nullStr(p.PropertyUUID))
	return err
}

func applyLoanTermUpdate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p loanTermPayload) error {
	var existingProduct string
	var deleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT product_uuid, deleted FROM loan_terms WHERE uuid = ?`, uuid).
		Scan(&existingProduct, &deleted)
	if err == sql.ErrNoRows {
		return opsync.Reject("loan_term not found")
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
	if p.PrincipalCents != nil && *p.PrincipalCents <= 0 {
		return opsync.Reject("principal_cents must be greater than 0")
	}
	if p.TermMonths != nil && *p.TermMonths <= 0 {
		return opsync.Reject("term_months must be greater than 0")
	}
	if p.Amortization != nil && !validAmortization(*p.Amortization) {
		return opsync.Reject("amortization must be annuity or linear")
	}
	if p.PaymentDay != nil && !validDayOfMonth(*p.PaymentDay) {
		return opsync.Reject("payment_day must be between 1 and 28")
	}
	if p.AnnualRateBps != nil && *p.AnnualRateBps < 0 {
		return opsync.Reject("annual_rate_bps must be non-negative")
	}

	sets := []string{}
	args := []any{}
	if p.PrincipalCents != nil {
		sets = append(sets, "principal_cents = ?")
		args = append(args, *p.PrincipalCents)
	}
	if p.AnnualRateBps != nil {
		sets = append(sets, "annual_rate_bps = ?")
		args = append(args, *p.AnnualRateBps)
	}
	if p.TermMonths != nil {
		sets = append(sets, "term_months = ?")
		args = append(args, *p.TermMonths)
	}
	if p.StartDate != nil {
		sets = append(sets, "start_date = ?")
		args = append(args, *p.StartDate)
	}
	if p.Amortization != nil {
		sets = append(sets, "amortization = ?")
		args = append(args, *p.Amortization)
	}
	if p.PaymentDay != nil {
		sets = append(sets, "payment_day = ?")
		args = append(args, *p.PaymentDay)
	}
	if p.PropertyUUID != nil {
		sets = append(sets, "property_uuid = ?")
		args = append(args, *p.PropertyUUID)
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')")
	args = append(args, uuid)

	_, err = ac.Tx.ExecContext(ctx,
		`UPDATE loan_terms SET `+strings.Join(sets, ", ")+` WHERE uuid = ?`, args...)
	return err
}

// LoanRefixApplier validates and projects `loan_refix` ops.
type LoanRefixApplier struct{}

// Kind returns the entity kind this applier owns.
func (LoanRefixApplier) Kind() string { return "loan_refix" }

type loanRefixPayload struct {
	ProductUUID   *string `json:"product_uuid"`
	FromDate      *string `json:"from_date"`
	ToDate        *string `json:"to_date"`
	AnnualRateBps *int64  `json:"annual_rate_bps"`
}

// Apply validates refix invariants and mutates the projection.
func (LoanRefixApplier) Apply(ctx context.Context, ac opsync.ApplyCtx, op opsync.Op) error {
	switch op.OpType {
	case opsync.OpDelete:
		_, err := ac.Tx.ExecContext(ctx,
			`UPDATE loan_refix_periods SET deleted = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE uuid = ?`,
			op.EntityUUID)
		return err
	case opsync.OpCreate, opsync.OpUpdate:
		var p loanRefixPayload
		if len(op.Payload) > 0 {
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return opsync.Reject("invalid loan_refix payload")
			}
		}
		if op.OpType == opsync.OpCreate {
			return applyLoanRefixCreate(ctx, ac, op.EntityUUID, p)
		}
		return applyLoanRefixUpdate(ctx, ac, op.EntityUUID, p)
	default:
		return opsync.Reject("unknown op_type")
	}
}

func applyLoanRefixCreate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p loanRefixPayload) error {
	productUUID := strDeref(p.ProductUUID)
	kind, ok := productKind(ctx, ac, productUUID)
	if !ok {
		return opsync.Reject("unknown product_uuid")
	}
	if kind != "mortgage" {
		return opsync.Reject("loan_refix requires a mortgage product")
	}
	from := strDeref(p.FromDate)
	to := strDeref(p.ToDate)
	if from == "" || to == "" || from >= to {
		return opsync.Reject("from_date must precede to_date")
	}
	if p.AnnualRateBps == nil || *p.AnnualRateBps < 0 {
		return opsync.Reject("annual_rate_bps must be non-negative")
	}
	if refixOverlaps(ctx, ac, productUUID, "", from, to) {
		return opsync.Reject("refix period overlaps an existing one")
	}

	_, err := ac.Tx.ExecContext(ctx,
		`INSERT INTO loan_refix_periods
		   (uuid, product_uuid, from_date, to_date, annual_rate_bps)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(uuid) DO NOTHING`,
		uuid, productUUID, from, to, *p.AnnualRateBps)
	return err
}

func applyLoanRefixUpdate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p loanRefixPayload) error {
	var productUUID, from, to string
	var deleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT product_uuid, from_date, to_date, deleted FROM loan_refix_periods WHERE uuid = ?`, uuid).
		Scan(&productUUID, &from, &to, &deleted)
	if err == sql.ErrNoRows {
		return opsync.Reject("loan_refix not found")
	}
	if err != nil {
		return err
	}
	if deleted == 1 {
		return nil
	}
	if p.ProductUUID != nil && *p.ProductUUID != productUUID {
		return opsync.Reject("product_uuid is immutable")
	}
	if p.FromDate != nil {
		from = *p.FromDate
	}
	if p.ToDate != nil {
		to = *p.ToDate
	}
	if from == "" || to == "" || from >= to {
		return opsync.Reject("from_date must precede to_date")
	}
	if p.AnnualRateBps != nil && *p.AnnualRateBps < 0 {
		return opsync.Reject("annual_rate_bps must be non-negative")
	}
	if (p.FromDate != nil || p.ToDate != nil) && refixOverlaps(ctx, ac, productUUID, uuid, from, to) {
		return opsync.Reject("refix period overlaps an existing one")
	}

	sets := []string{}
	args := []any{}
	if p.FromDate != nil {
		sets = append(sets, "from_date = ?")
		args = append(args, *p.FromDate)
	}
	if p.ToDate != nil {
		sets = append(sets, "to_date = ?")
		args = append(args, *p.ToDate)
	}
	if p.AnnualRateBps != nil {
		sets = append(sets, "annual_rate_bps = ?")
		args = append(args, *p.AnnualRateBps)
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')")
	args = append(args, uuid)

	_, err = ac.Tx.ExecContext(ctx,
		`UPDATE loan_refix_periods SET `+strings.Join(sets, ", ")+` WHERE uuid = ?`, args...)
	return err
}

// refixOverlaps reports whether [from,to) overlaps any non-deleted refix for the
// product, excluding excludeUUID (empty on create). Date strings sort lexically.
func refixOverlaps(ctx context.Context, ac opsync.ApplyCtx, productUUID, excludeUUID, from, to string) bool {
	var n int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM loan_refix_periods
		 WHERE product_uuid = ? AND deleted = 0 AND uuid != ?
		   AND from_date < ? AND to_date > ?`,
		productUUID, excludeUUID, to, from).Scan(&n)
	return err == nil && n > 0
}

func productKind(ctx context.Context, ac opsync.ApplyCtx, uuid string) (string, bool) {
	var kind string
	var deleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT kind, deleted FROM products WHERE uuid = ?`, uuid).Scan(&kind, &deleted)
	if err != nil || deleted == 1 {
		return "", false
	}
	return kind, true
}

func validAmortization(a string) bool { return a == "annuity" || a == "linear" }

// GetLoanTerm returns the (non-deleted) loan term for a product, or ErrNotFound.
func (s *Store) GetLoanTerm(ctx context.Context, productUUID string) (LoanTerm, error) {
	row := s.DB.QueryRowContext(ctx,
		`SELECT uuid, product_uuid, principal_cents, annual_rate_bps, term_months,
		        start_date, amortization, payment_day, property_uuid, deleted, created_at, updated_at
		 FROM loan_terms WHERE product_uuid = ? AND deleted = 0`, productUUID)
	var t LoanTerm
	var deleted int
	err := row.Scan(&t.UUID, &t.ProductUUID, &t.PrincipalCents, &t.AnnualRateBps, &t.TermMonths,
		&t.StartDate, &t.Amortization, &t.PaymentDay, &t.PropertyUUID, &deleted, &t.CreatedAt, &t.UpdatedAt)
	if err == sql.ErrNoRows {
		return LoanTerm{}, ErrNotFound
	}
	if err != nil {
		return LoanTerm{}, err
	}
	t.Deleted = deleted == 1
	return t, nil
}

// ListRefixPeriods returns a mortgage's non-deleted refix periods, oldest first.
func (s *Store) ListRefixPeriods(ctx context.Context, productUUID string) ([]RefixPeriod, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT uuid, product_uuid, from_date, to_date, annual_rate_bps, deleted, created_at, updated_at
		 FROM loan_refix_periods WHERE product_uuid = ? AND deleted = 0 ORDER BY from_date`, productUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var periods []RefixPeriod
	for rows.Next() {
		var r RefixPeriod
		var deleted int
		if err := rows.Scan(&r.UUID, &r.ProductUUID, &r.FromDate, &r.ToDate, &r.AnnualRateBps,
			&deleted, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Deleted = deleted == 1
		periods = append(periods, r)
	}
	return periods, rows.Err()
}

// LoanPayment is a posted loan payment used as an actual repayment input.
type LoanPayment struct {
	UUID           string
	BookedAt       string
	AmountCents    int64
	PrincipalCents sql.NullInt64
	InterestCents  sql.NullInt64
	PaymentType    sql.NullString
}

// ListExtraLoanPayments returns posted extra repayments on a loan product,
// oldest first — the actual early repayments the schedule must fold in.
func (s *Store) ListExtraLoanPayments(ctx context.Context, productUUID string) ([]LoanPayment, error) {
	all, err := s.ListLoanPayments(ctx, productUUID)
	if err != nil {
		return nil, err
	}
	out := make([]LoanPayment, 0, len(all))
	for _, payment := range all {
		if payment.PaymentType.Valid && payment.PaymentType.String == "extra" {
			out = append(out, payment)
		}
	}
	return out, nil
}

// ListLoanPayments returns all posted scheduled and extra loan payments, oldest first.
func (s *Store) ListLoanPayments(ctx context.Context, productUUID string) ([]LoanPayment, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT uuid, booked_at, amount_cents, loan_principal_cents, loan_interest_cents, loan_payment_type
		 FROM transactions
		 WHERE product_uuid = ? AND deleted = 0 AND status = 'posted' AND loan_payment_type IN ('scheduled', 'extra')
		 ORDER BY booked_at`, productUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var payments []LoanPayment
	for rows.Next() {
		var p LoanPayment
		if err := rows.Scan(&p.UUID, &p.BookedAt, &p.AmountCents, &p.PrincipalCents,
			&p.InterestCents, &p.PaymentType); err != nil {
			return nil, err
		}
		payments = append(payments, p)
	}
	return payments, rows.Err()
}
