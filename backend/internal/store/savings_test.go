package store_test

import (
	"context"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/store"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
)

func newSavingsRegistry() *opsync.Registry {
	r := newRegistry()
	r.Register(store.SavingsGoalApplier{})
	r.Register(store.SavingsGoalExpenseApplier{})
	return r
}

func TestSavingsGoalApplierCreateAndOneToOne(t *testing.T) {
	db := newTenantDB(t)
	reg := newSavingsRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "sav1", opsync.OpCreate, savingsProduct())))
	mustAccept(t, push(t, db, reg, op("savings_goal", "goal1", opsync.OpCreate, map[string]any{
		"product_uuid": "sav1", "name": "Flat buffer", "buffer_months": 6,
		"target_horizon_months": 12,
	})))

	got, err := store.NewStore(db).GetSavingsGoal(ctx, "sav1")
	if err != nil {
		t.Fatalf("get goal: %v", err)
	}
	if got.Name != "Flat buffer" || got.BufferMonths != 6 {
		t.Fatalf("unexpected goal %+v", got)
	}

	mustReject(t, push(t, db, reg, op("savings_goal", "goal2", opsync.OpCreate, map[string]any{
		"product_uuid": "sav1", "name": "Second", "buffer_months": 3,
	})))
}

func TestSavingsGoalApplierRejectionsAndDelete(t *testing.T) {
	db := newTenantDB(t)
	reg := newSavingsRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "cur1", opsync.OpCreate, currentProduct())))
	mustReject(t, push(t, db, reg, op("savings_goal", "bad1", opsync.OpCreate, map[string]any{
		"product_uuid": "cur1", "name": "Wrong", "buffer_months": 6,
	})))

	mustAccept(t, push(t, db, reg, op("product", "sav1", opsync.OpCreate, savingsProduct())))
	cases := []map[string]any{
		{"product_uuid": "sav1", "name": "", "buffer_months": 6},
		{"product_uuid": "sav1", "name": "Buffer", "buffer_months": 0},
		{"product_uuid": "sav1", "name": "Buffer", "buffer_months": 6, "target_horizon_months": 0},
		{"product_uuid": "sav1", "name": "Buffer", "buffer_months": 6, "target_date": "bad"},
		{"product_uuid": "missing", "name": "Buffer", "buffer_months": 6},
	}
	for i, c := range cases {
		mustReject(t, push(t, db, reg, op("savings_goal", "bad"+itoa(int64(i+2)), opsync.OpCreate, c)))
	}

	mustAccept(t, push(t, db, reg, op("savings_goal", "goal1", opsync.OpCreate, map[string]any{
		"product_uuid": "sav1", "name": "Buffer", "buffer_months": 6,
	})))
	mustAccept(t, push(t, db, reg, op("savings_goal", "goal1", opsync.OpDelete, nil)))
	if _, err := store.NewStore(db).GetSavingsGoal(ctx, "sav1"); err != store.ErrNotFound {
		t.Fatalf("deleted goal lookup: got %v want ErrNotFound", err)
	}
}

func TestSavingsGoalExpenseApplierCreateUpdateDelete(t *testing.T) {
	db := newTenantDB(t)
	reg := newSavingsRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "sav1", opsync.OpCreate, savingsProduct())))
	mustAccept(t, push(t, db, reg, op("savings_goal", "goal1", opsync.OpCreate, map[string]any{
		"product_uuid": "sav1", "name": "Buffer", "buffer_months": 6,
	})))
	mustAccept(t, push(t, db, reg, op("savings_goal_expense", "exp1", opsync.OpCreate, map[string]any{
		"goal_uuid": "goal1", "label": "Mortgage", "amount_cents": 100000,
		"currency": "EUR", "sort_order": 1,
	})))
	mustAccept(t, push(t, db, reg, op("savings_goal_expense", "exp1", opsync.OpUpdate, map[string]any{
		"label": "Rent", "amount_cents": 90000, "currency": "EUR",
	})))

	expenses, err := store.NewStore(db).ListSavingsGoalExpenses(ctx, "goal1")
	if err != nil {
		t.Fatalf("list expenses: %v", err)
	}
	if len(expenses) != 1 || expenses[0].Label != "Rent" || expenses[0].AmountCents != 90000 {
		t.Fatalf("unexpected expenses %+v", expenses)
	}

	mustAccept(t, push(t, db, reg, op("savings_goal_expense", "exp1", opsync.OpDelete, nil)))
	expenses, err = store.NewStore(db).ListSavingsGoalExpenses(ctx, "goal1")
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	if len(expenses) != 0 {
		t.Fatalf("expected deleted expense hidden, got %+v", expenses)
	}
}

func TestSavingsGoalExpenseApplierRejections(t *testing.T) {
	db := newTenantDB(t)
	reg := newSavingsRegistry()

	mustAccept(t, push(t, db, reg, op("product", "sav1", opsync.OpCreate, savingsProduct())))
	mustAccept(t, push(t, db, reg, op("savings_goal", "goal1", opsync.OpCreate, map[string]any{
		"product_uuid": "sav1", "name": "Buffer", "buffer_months": 6,
	})))

	cases := []map[string]any{
		{"goal_uuid": "missing", "label": "X", "amount_cents": 1, "currency": "EUR"},
		{"goal_uuid": "goal1", "label": "", "amount_cents": 1, "currency": "EUR"},
		{"goal_uuid": "goal1", "label": "X", "amount_cents": 0, "currency": "EUR"},
		{"goal_uuid": "goal1", "label": "X", "amount_cents": 1, "currency": "USD"},
		{"goal_uuid": "goal1", "label": "X", "amount_cents": 1, "currency": "EUR", "sort_order": -1},
	}
	for i, c := range cases {
		mustReject(t, push(t, db, reg, op("savings_goal_expense", "bad"+itoa(int64(i)), opsync.OpCreate, c)))
	}
}
