package store_test

import (
	"context"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/store"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
)

func newLoanRegistry() *opsync.Registry {
	r := newRegistry()
	r.Register(store.LoanTermApplier{})
	r.Register(store.LoanRefixApplier{})
	return r
}

func mortgageProduct() map[string]any {
	return map[string]any{
		"kind": "mortgage", "name": "Home", "bank_code": "slsp", "currency": "EUR",
	}
}

func loanProduct() map[string]any {
	return map[string]any{
		"kind": "loan", "name": "Car", "bank_code": "slsp", "currency": "EUR",
	}
}

func TestLoanTermApplierCreateAndOneToOne(t *testing.T) {
	db := newTenantDB(t)
	reg := newLoanRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "loan1", opsync.OpCreate, loanProduct())))
	mustAccept(t, push(t, db, reg, op("loan_term", "term1", opsync.OpCreate, map[string]any{
		"product_uuid": "loan1", "principal_cents": 1000000, "annual_rate_bps": 450,
		"term_months": 60, "start_date": "2026-01-01", "amortization": "annuity", "payment_day": 15,
	})))

	got, err := store.NewStore(db).GetLoanTerm(ctx, "loan1")
	if err != nil {
		t.Fatalf("get term: %v", err)
	}
	if got.PrincipalCents != 1000000 || got.TermMonths != 60 || got.Amortization != "annuity" {
		t.Fatalf("unexpected term %+v", got)
	}

	// A second term for the same product is rejected (1:1).
	mustReject(t, push(t, db, reg, op("loan_term", "term2", opsync.OpCreate, map[string]any{
		"product_uuid": "loan1", "principal_cents": 500000, "term_months": 12, "start_date": "2026-01-01",
	})))
}

func TestLoanTermApplierRejections(t *testing.T) {
	db := newTenantDB(t)
	reg := newLoanRegistry()

	// loan_term on a non-loan product is rejected.
	mustAccept(t, push(t, db, reg, op("product", "cur1", opsync.OpCreate, currentProduct())))
	mustReject(t, push(t, db, reg, op("loan_term", "bad1", opsync.OpCreate, map[string]any{
		"product_uuid": "cur1", "principal_cents": 1000, "term_months": 12, "start_date": "2026-01-01",
	})))

	mustAccept(t, push(t, db, reg, op("product", "loan1", opsync.OpCreate, loanProduct())))
	cases := []map[string]any{
		{"product_uuid": "loan1", "principal_cents": 0, "term_months": 12, "start_date": "2026-01-01"},
		{"product_uuid": "loan1", "principal_cents": 1000, "term_months": 0, "start_date": "2026-01-01"},
		{"product_uuid": "loan1", "principal_cents": 1000, "term_months": 12, "start_date": "2026-01-01", "amortization": "weird"},
		{"product_uuid": "loan1", "principal_cents": 1000, "term_months": 12, "start_date": "2026-01-01", "payment_day": 31},
		{"product_uuid": "missing", "principal_cents": 1000, "term_months": 12, "start_date": "2026-01-01"},
	}
	for i, c := range cases {
		mustReject(t, push(t, db, reg, op("loan_term", "bt"+itoa(int64(i)), opsync.OpCreate, c)))
	}
}

func TestLoanRefixApplierOverlap(t *testing.T) {
	db := newTenantDB(t)
	reg := newLoanRegistry()

	mustAccept(t, push(t, db, reg, op("product", "m1", opsync.OpCreate, mortgageProduct())))
	mustAccept(t, push(t, db, reg, op("loan_refix", "r1", opsync.OpCreate, map[string]any{
		"product_uuid": "m1", "from_date": "2026-01-01", "to_date": "2031-01-01", "annual_rate_bps": 300,
	})))
	// Non-overlapping subsequent period is accepted.
	mustAccept(t, push(t, db, reg, op("loan_refix", "r2", opsync.OpCreate, map[string]any{
		"product_uuid": "m1", "from_date": "2031-01-01", "to_date": "2036-01-01", "annual_rate_bps": 450,
	})))
	// Overlapping period is rejected.
	mustReject(t, push(t, db, reg, op("loan_refix", "r3", opsync.OpCreate, map[string]any{
		"product_uuid": "m1", "from_date": "2030-06-01", "to_date": "2032-01-01", "annual_rate_bps": 500,
	})))

	periods, err := store.NewStore(db).ListRefixPeriods(context.Background(), "m1")
	if err != nil {
		t.Fatalf("list refix: %v", err)
	}
	if len(periods) != 2 {
		t.Fatalf("expected 2 refix periods, got %d", len(periods))
	}
}

func TestLoanRefixRequiresMortgage(t *testing.T) {
	db := newTenantDB(t)
	reg := newLoanRegistry()

	mustAccept(t, push(t, db, reg, op("product", "loan1", opsync.OpCreate, loanProduct())))
	mustReject(t, push(t, db, reg, op("loan_refix", "r1", opsync.OpCreate, map[string]any{
		"product_uuid": "loan1", "from_date": "2026-01-01", "to_date": "2031-01-01", "annual_rate_bps": 300,
	})))
}

func TestTransactionLoanFields(t *testing.T) {
	db := newTenantDB(t)
	reg := newLoanRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "loan1", opsync.OpCreate, loanProduct())))

	// Loan payment with a reconciling split is accepted.
	mustAccept(t, push(t, db, reg, op("transaction", "pay1", opsync.OpCreate, map[string]any{
		"product_uuid": "loan1", "booked_at": "2026-02-15T00:00:00Z", "direction": "out",
		"amount_cents": 50000, "currency": "EUR",
		"loan_principal_cents": 30000, "loan_interest_cents": 20000, "loan_payment_type": "scheduled",
	})))

	// Split that does not reconcile to amount is rejected.
	mustReject(t, push(t, db, reg, op("transaction", "pay2", opsync.OpCreate, map[string]any{
		"product_uuid": "loan1", "booked_at": "2026-03-15T00:00:00Z", "direction": "out",
		"amount_cents": 50000, "currency": "EUR",
		"loan_principal_cents": 30000, "loan_interest_cents": 10000, "loan_payment_type": "scheduled",
	})))

	// direction in is rejected for a loan payment.
	mustReject(t, push(t, db, reg, op("transaction", "pay3", opsync.OpCreate, map[string]any{
		"product_uuid": "loan1", "booked_at": "2026-04-15T00:00:00Z", "direction": "in",
		"amount_cents": 50000, "currency": "EUR", "loan_payment_type": "scheduled",
	})))

	// Loan fields on a non-loan product are rejected.
	mustAccept(t, push(t, db, reg, op("product", "cur1", opsync.OpCreate, currentProduct())))
	mustReject(t, push(t, db, reg, op("transaction", "pay4", opsync.OpCreate, map[string]any{
		"product_uuid": "cur1", "booked_at": "2026-04-15T00:00:00Z", "direction": "out",
		"amount_cents": 50000, "currency": "EUR", "loan_payment_type": "scheduled",
	})))

	// An extra repayment is listed for the schedule engine.
	mustAccept(t, push(t, db, reg, op("transaction", "extra1", opsync.OpCreate, map[string]any{
		"product_uuid": "loan1", "booked_at": "2026-06-15T00:00:00Z", "direction": "out",
		"amount_cents": 100000, "currency": "EUR",
		"loan_principal_cents": 100000, "loan_interest_cents": 0, "loan_payment_type": "extra",
	})))
	extras, err := store.NewStore(db).ListExtraLoanPayments(ctx, "loan1")
	if err != nil {
		t.Fatalf("list extras: %v", err)
	}
	if len(extras) != 1 || extras[0].UUID != "extra1" {
		t.Fatalf("unexpected extras %+v", extras)
	}
	payments, err := store.NewStore(db).ListLoanPayments(ctx, "loan1")
	if err != nil {
		t.Fatalf("list loan payments: %v", err)
	}
	if len(payments) != 2 {
		t.Fatalf("expected 2 loan payments, got %d", len(payments))
	}
}
