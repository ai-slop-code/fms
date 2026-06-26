package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
)

// SavingsGoal is the tenant-side projection for a savings buffer goal.
type SavingsGoal struct {
	UUID                string         `json:"uuid"`
	ProductUUID         string         `json:"product_uuid"`
	Name                string         `json:"name"`
	BufferMonths        int64          `json:"buffer_months"`
	TargetDate          sql.NullString `json:"-"`
	TargetHorizonMonths sql.NullInt64  `json:"-"`
	Deleted             bool           `json:"deleted"`
	CreatedAt           string         `json:"created_at"`
	UpdatedAt           string         `json:"updated_at"`
}

// SavingsGoalExpense is a manual monthly planning line owned by a savings goal.
type SavingsGoalExpense struct {
	UUID                  string         `json:"uuid"`
	GoalUUID              string         `json:"goal_uuid"`
	Label                 string         `json:"label"`
	AmountCents           int64          `json:"amount_cents"`
	Currency              string         `json:"currency"`
	SortOrder             int64          `json:"sort_order"`
	LinkedCategoryUUID    sql.NullString `json:"-"`
	LinkedTransactionUUID sql.NullString `json:"-"`
	LinkedRecurringUUID   sql.NullString `json:"-"`
	Deleted               bool           `json:"deleted"`
	CreatedAt             string         `json:"created_at"`
	UpdatedAt             string         `json:"updated_at"`
}

// SavingsGoalApplier validates and projects `savings_goal` ops.
type SavingsGoalApplier struct{}

// Kind returns the entity kind this applier owns.
func (SavingsGoalApplier) Kind() string { return "savings_goal" }

type savingsGoalPayload struct {
	ProductUUID         *string        `json:"product_uuid"`
	Name                *string        `json:"name"`
	BufferMonths        *int64         `json:"buffer_months"`
	TargetDate          nullableString `json:"target_date"`
	TargetHorizonMonths nullableInt64  `json:"target_horizon_months"`
}

// Apply validates savings-goal invariants and mutates the projection.
func (SavingsGoalApplier) Apply(ctx context.Context, ac opsync.ApplyCtx, op opsync.Op) error {
	switch op.OpType {
	case opsync.OpDelete:
		_, err := ac.Tx.ExecContext(ctx,
			`UPDATE savings_goals SET deleted = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE uuid = ?`,
			op.EntityUUID)
		return err
	case opsync.OpCreate, opsync.OpUpdate:
		var p savingsGoalPayload
		if len(op.Payload) > 0 {
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return opsync.Reject("invalid savings_goal payload")
			}
		}
		if op.OpType == opsync.OpCreate {
			return applySavingsGoalCreate(ctx, ac, op.EntityUUID, p)
		}
		return applySavingsGoalUpdate(ctx, ac, op.EntityUUID, p)
	default:
		return opsync.Reject("unknown op_type")
	}
}

func applySavingsGoalCreate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p savingsGoalPayload) error {
	productUUID := strDeref(p.ProductUUID)
	kind, ok := productKind(ctx, ac, productUUID)
	if !ok {
		return opsync.Reject("unknown product_uuid")
	}
	if kind != "savings" {
		return opsync.Reject("savings_goal requires a savings product")
	}
	var existing int
	if err := ac.Tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM savings_goals WHERE product_uuid = ? AND deleted = 0`, productUUID).
		Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return opsync.Reject("a savings_goal already exists for this product")
	}
	name := strings.TrimSpace(strDeref(p.Name))
	if name == "" {
		return opsync.Reject("name is required")
	}
	if err := validateSavingsGoalFields(p, true); err != nil {
		return err
	}

	_, err := ac.Tx.ExecContext(ctx,
		`INSERT INTO savings_goals
		   (uuid, product_uuid, name, buffer_months, target_date, target_horizon_months)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(uuid) DO NOTHING`,
		uuid, productUUID, name, *p.BufferMonths, p.TargetDate.arg(), p.TargetHorizonMonths.arg())
	return err
}

func applySavingsGoalUpdate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p savingsGoalPayload) error {
	var existingProduct string
	var deleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT product_uuid, deleted FROM savings_goals WHERE uuid = ?`, uuid).
		Scan(&existingProduct, &deleted)
	if err == sql.ErrNoRows {
		return opsync.Reject("savings_goal not found")
	}
	if err != nil {
		return err
	}
	if deleted == 1 {
		return nil
	}
	if p.ProductUUID != nil && *p.ProductUUID != existingProduct {
		return opsync.Reject("product_uuid is immutable")
	}
	if p.Name != nil && strings.TrimSpace(*p.Name) == "" {
		return opsync.Reject("name is required")
	}
	if err := validateSavingsGoalFields(p, false); err != nil {
		return err
	}

	sets := []string{}
	args := []any{}
	if p.Name != nil {
		sets = append(sets, "name = ?")
		args = append(args, strings.TrimSpace(*p.Name))
	}
	if p.BufferMonths != nil {
		sets = append(sets, "buffer_months = ?")
		args = append(args, *p.BufferMonths)
	}
	if p.TargetDate.Set {
		sets = append(sets, "target_date = ?")
		args = append(args, p.TargetDate.arg())
	}
	if p.TargetHorizonMonths.Set {
		sets = append(sets, "target_horizon_months = ?")
		args = append(args, p.TargetHorizonMonths.arg())
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')")
	args = append(args, uuid)

	_, err = ac.Tx.ExecContext(ctx,
		`UPDATE savings_goals SET `+strings.Join(sets, ", ")+` WHERE uuid = ?`, args...)
	return err
}

func validateSavingsGoalFields(p savingsGoalPayload, requireRequired bool) error {
	if requireRequired && p.BufferMonths == nil {
		return opsync.Reject("buffer_months must be greater than 0")
	}
	if p.BufferMonths != nil && *p.BufferMonths <= 0 {
		return opsync.Reject("buffer_months must be greater than 0")
	}
	if p.TargetHorizonMonths.Set && p.TargetHorizonMonths.Valid && p.TargetHorizonMonths.Int64 <= 0 {
		return opsync.Reject("target_horizon_months must be greater than 0")
	}
	if p.TargetDate.Set && p.TargetDate.Valid && p.TargetDate.String != "" {
		if _, err := time.Parse("2006-01-02", p.TargetDate.String); err != nil {
			return opsync.Reject("target_date must be an RFC3339 date")
		}
	}
	return nil
}

type nullableString struct {
	Set bool
	sql.NullString
}

func (v *nullableString) UnmarshalJSON(data []byte) error {
	v.Set = true
	if string(data) == "null" {
		v.Valid = false
		v.String = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	v.String = s
	v.Valid = true
	return nil
}

func (v nullableString) arg() any {
	if !v.Valid {
		return nil
	}
	return v.String
}

type nullableInt64 struct {
	Set bool
	sql.NullInt64
}

func (v *nullableInt64) UnmarshalJSON(data []byte) error {
	v.Set = true
	if string(data) == "null" {
		v.Valid = false
		v.Int64 = 0
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	v.Int64 = n
	v.Valid = true
	return nil
}

func (v nullableInt64) arg() any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

// SavingsGoalExpenseApplier validates and projects `savings_goal_expense` ops.
type SavingsGoalExpenseApplier struct{}

// Kind returns the entity kind this applier owns.
func (SavingsGoalExpenseApplier) Kind() string { return "savings_goal_expense" }

type savingsExpensePayload struct {
	GoalUUID              *string `json:"goal_uuid"`
	Label                 *string `json:"label"`
	AmountCents           *int64  `json:"amount_cents"`
	Currency              *string `json:"currency"`
	SortOrder             *int64  `json:"sort_order"`
	LinkedCategoryUUID    *string `json:"linked_category_uuid"`
	LinkedTransactionUUID *string `json:"linked_transaction_uuid"`
	LinkedRecurringUUID   *string `json:"linked_recurring_uuid"`
}

// Apply validates savings expense-line invariants and mutates the projection.
func (SavingsGoalExpenseApplier) Apply(ctx context.Context, ac opsync.ApplyCtx, op opsync.Op) error {
	switch op.OpType {
	case opsync.OpDelete:
		_, err := ac.Tx.ExecContext(ctx,
			`UPDATE savings_goal_expenses SET deleted = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE uuid = ?`,
			op.EntityUUID)
		return err
	case opsync.OpCreate, opsync.OpUpdate:
		var p savingsExpensePayload
		if len(op.Payload) > 0 {
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return opsync.Reject("invalid savings_goal_expense payload")
			}
		}
		if op.OpType == opsync.OpCreate {
			return applySavingsExpenseCreate(ctx, ac, op.EntityUUID, p)
		}
		return applySavingsExpenseUpdate(ctx, ac, op.EntityUUID, p)
	default:
		return opsync.Reject("unknown op_type")
	}
}

func applySavingsExpenseCreate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p savingsExpensePayload) error {
	goalUUID := strDeref(p.GoalUUID)
	productCurrency, err := savingsGoalProductCurrency(ctx, ac, goalUUID)
	if err != nil {
		return err
	}
	label := strings.TrimSpace(strDeref(p.Label))
	if label == "" {
		return opsync.Reject("label is required")
	}
	if err := validateSavingsExpenseFields(p, productCurrency, true); err != nil {
		return err
	}

	_, err = ac.Tx.ExecContext(ctx,
		`INSERT INTO savings_goal_expenses
		   (uuid, goal_uuid, label, amount_cents, currency, sort_order,
		    linked_category_uuid, linked_transaction_uuid, linked_recurring_uuid)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(uuid) DO NOTHING`,
		uuid, goalUUID, label, *p.AmountCents, strings.ToUpper(strDeref(p.Currency)), int64Deref(p.SortOrder),
		nullStr(p.LinkedCategoryUUID), nullStr(p.LinkedTransactionUUID), nullStr(p.LinkedRecurringUUID))
	return err
}

func applySavingsExpenseUpdate(ctx context.Context, ac opsync.ApplyCtx, uuid string, p savingsExpensePayload) error {
	var existingGoal string
	var deleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT goal_uuid, deleted FROM savings_goal_expenses WHERE uuid = ?`, uuid).
		Scan(&existingGoal, &deleted)
	if err == sql.ErrNoRows {
		return opsync.Reject("savings_goal_expense not found")
	}
	if err != nil {
		return err
	}
	if deleted == 1 {
		return nil
	}
	if p.GoalUUID != nil && *p.GoalUUID != existingGoal {
		return opsync.Reject("goal_uuid is immutable")
	}
	productCurrency, err := savingsGoalProductCurrency(ctx, ac, existingGoal)
	if err != nil {
		return err
	}
	if p.Label != nil && strings.TrimSpace(*p.Label) == "" {
		return opsync.Reject("label is required")
	}
	if err := validateSavingsExpenseFields(p, productCurrency, false); err != nil {
		return err
	}

	sets := []string{}
	args := []any{}
	if p.Label != nil {
		sets = append(sets, "label = ?")
		args = append(args, strings.TrimSpace(*p.Label))
	}
	if p.AmountCents != nil {
		sets = append(sets, "amount_cents = ?")
		args = append(args, *p.AmountCents)
	}
	if p.Currency != nil {
		sets = append(sets, "currency = ?")
		args = append(args, strings.ToUpper(*p.Currency))
	}
	if p.SortOrder != nil {
		sets = append(sets, "sort_order = ?")
		args = append(args, *p.SortOrder)
	}
	if p.LinkedCategoryUUID != nil {
		sets = append(sets, "linked_category_uuid = ?")
		args = append(args, nullStr(p.LinkedCategoryUUID))
	}
	if p.LinkedTransactionUUID != nil {
		sets = append(sets, "linked_transaction_uuid = ?")
		args = append(args, nullStr(p.LinkedTransactionUUID))
	}
	if p.LinkedRecurringUUID != nil {
		sets = append(sets, "linked_recurring_uuid = ?")
		args = append(args, nullStr(p.LinkedRecurringUUID))
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')")
	args = append(args, uuid)

	_, err = ac.Tx.ExecContext(ctx,
		`UPDATE savings_goal_expenses SET `+strings.Join(sets, ", ")+` WHERE uuid = ?`, args...)
	return err
}

func validateSavingsExpenseFields(p savingsExpensePayload, productCurrency string, requireRequired bool) error {
	if requireRequired && p.AmountCents == nil {
		return opsync.Reject("amount_cents must be greater than 0")
	}
	if p.AmountCents != nil && *p.AmountCents <= 0 {
		return opsync.Reject("amount_cents must be greater than 0")
	}
	if requireRequired && p.Currency == nil {
		return opsync.Reject("currency must match the savings product currency")
	}
	if p.Currency != nil && strings.ToUpper(*p.Currency) != productCurrency {
		return opsync.Reject("currency must match the savings product currency")
	}
	if p.SortOrder != nil && *p.SortOrder < 0 {
		return opsync.Reject("sort_order must be non-negative")
	}
	return nil
}

func savingsGoalProductCurrency(ctx context.Context, ac opsync.ApplyCtx, goalUUID string) (string, error) {
	var currency, kind string
	var goalDeleted, productDeleted int
	err := ac.Tx.QueryRowContext(ctx,
		`SELECT p.currency, p.kind, g.deleted, p.deleted
		 FROM savings_goals g
		 JOIN products p ON p.uuid = g.product_uuid
		 WHERE g.uuid = ?`, goalUUID).
		Scan(&currency, &kind, &goalDeleted, &productDeleted)
	if err == sql.ErrNoRows {
		return "", opsync.Reject("unknown goal_uuid")
	}
	if err != nil {
		return "", err
	}
	if goalDeleted == 1 {
		return "", opsync.Reject("savings_goal is deleted")
	}
	if productDeleted == 1 || kind != "savings" {
		return "", opsync.Reject("savings_goal requires a savings product")
	}
	return currency, nil
}

// GetSavingsGoal returns the non-deleted savings goal for a product.
func (s *Store) GetSavingsGoal(ctx context.Context, productUUID string) (SavingsGoal, error) {
	row := s.DB.QueryRowContext(ctx,
		`SELECT uuid, product_uuid, name, buffer_months, target_date, target_horizon_months,
		        deleted, created_at, updated_at
		 FROM savings_goals WHERE product_uuid = ? AND deleted = 0`, productUUID)
	var g SavingsGoal
	var deleted int
	err := row.Scan(&g.UUID, &g.ProductUUID, &g.Name, &g.BufferMonths, &g.TargetDate,
		&g.TargetHorizonMonths, &deleted, &g.CreatedAt, &g.UpdatedAt)
	if err == sql.ErrNoRows {
		return SavingsGoal{}, ErrNotFound
	}
	if err != nil {
		return SavingsGoal{}, err
	}
	g.Deleted = deleted == 1
	return g, nil
}

// ListSavingsGoalExpenses returns non-deleted expense lines ordered by sort order.
func (s *Store) ListSavingsGoalExpenses(ctx context.Context, goalUUID string) ([]SavingsGoalExpense, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT uuid, goal_uuid, label, amount_cents, currency, sort_order,
		        linked_category_uuid, linked_transaction_uuid, linked_recurring_uuid,
		        deleted, created_at, updated_at
		 FROM savings_goal_expenses WHERE goal_uuid = ? AND deleted = 0 ORDER BY sort_order, created_at`, goalUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var expenses []SavingsGoalExpense
	for rows.Next() {
		var e SavingsGoalExpense
		var deleted int
		if err := rows.Scan(&e.UUID, &e.GoalUUID, &e.Label, &e.AmountCents, &e.Currency, &e.SortOrder,
			&e.LinkedCategoryUUID, &e.LinkedTransactionUUID, &e.LinkedRecurringUUID,
			&deleted, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		e.Deleted = deleted == 1
		expenses = append(expenses, e)
	}
	return expenses, rows.Err()
}
