# 09 — Savings

> Status: **Draft (for review)** · Track: **Feature**. Depends on:
> [01](./01-app-skeleton.md)–[04](./04-frontend-shell.md) and
> [05-products-and-ledger.md](./05-products-and-ledger.md) (extends
> `products` with a new `savings` kind and reuses the transaction ledger).
> References: Architecture §4, §7, §9;
> [AI_Agent_Coding_Style.md](./AI_Agent_Coding_Style.md).

---

## 1. Purpose & scope

Add a **Savings** product type for cash-buffer goals backed by a real bank
account. A user defines the monthly expenses covered by the buffer, chooses
how many months to hold in cash, and FMS derives the target amount. Progress
comes from the actual ledger balance of the Savings product.

Example: for a flat buffer, the user enters monthly expense lines such as
mortgage, utilities, insurance, and electricity. If the monthly total is
1 500 EUR and the buffer is 6 months, the saving goal is 9 000 EUR.

### 1.1 In scope

- Product kind **`savings`**.
- One savings goal per Savings product.
- Manual monthly expense lines owned by that goal.
- Derived target: `sum(monthly expense lines) * buffer_months`.
- Progress based on the Savings product ledger balance.
- Display-only funded / underfunded / overfunded state.
- Suggested monthly contribution amount when the user provides a target date
  or target horizon.
- Future-compatible fields for linking manual expense lines to recurring
  transactions/categories later.

### 1.2 Out of scope

- Automatic bank transfers or payment initiation.
- Multi-goal allocation within one Savings account.
- Non-monthly expense frequencies in v1.
- Automatic detection of recurring expenses from imported transactions.
- Category/rule implementation; this spec only reserves link fields.
- Forecasting interest income or savings account yields.

### 1.3 Decisions locked

| Topic | Decision |
| --- | --- |
| Product model | New `products.kind = 'savings'`. |
| Ledger | Savings products use normal `transaction` rows like current accounts. |
| Goal cardinality | One Savings product has one active savings goal. |
| Expense inputs | Manual in v1; monthly only. |
| Future linking | Expense lines reserve optional links to transaction/category/recurring entities later. |
| Target math | `monthly_total_cents * buffer_months`; no extra adjustments in v1. |
| Progress | Calculated from Savings product ledger balance. |
| Completion | Display-only funded/overfunded state; no automatic behavior. |
| Contribution suggestion | Supported when a target date or months-to-fund value is provided. |

---

## 2. Entity kinds & sync

All mutable Savings entities are sync-tracked (Architecture §7). Mutations
are ops appended to the client outbox and applied server-side by registered
appliers.

- `product` — existing entity kind, extended to accept `kind = "savings"`.
- `savings_goal` — one goal per Savings product.
- `savings_goal_expense` — manual monthly planning line owned by a goal.

Savings account activity uses the existing `transaction` entity kind from
[05](./05-products-and-ledger.md). Expense lines are **not transactions**:
they are planning inputs used to calculate the buffer target. Keeping them
separate prevents the goal model from distorting real account balances,
spending reports, and imports.

---

## 3. Tenant data model (`internal/migrate/tenant/000007_savings.up.sql`)

This feature adds new tables and extends product validation to allow
`kind = 'savings'`. It does not edit shipped migrations.

### 3.1 Savings goals

```sql
CREATE TABLE savings_goals (
  id                         INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                       TEXT NOT NULL UNIQUE,
  product_uuid               TEXT NOT NULL UNIQUE REFERENCES products(uuid),
  name                       TEXT NOT NULL,
  buffer_months              INTEGER NOT NULL,
  target_date                TEXT, -- RFC3339 date; optional contribution horizon
  target_horizon_months      INTEGER, -- optional alternative to target_date
  deleted                    INTEGER NOT NULL DEFAULT 0,
  created_at                 TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at                 TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_savings_goals_product
  ON savings_goals(product_uuid)
  WHERE deleted = 0;
```

Notes:
- `product_uuid` is unique because v1 supports one goal per Savings product.
- `buffer_months` is an integer number of months, e.g. `6`.
- `target_date` and `target_horizon_months` are optional and used only to
  suggest a monthly contribution. If both are absent, FMS shows remaining
  amount but no contribution schedule. If both are present, `target_date`
  wins.

### 3.2 Monthly expense lines

```sql
CREATE TABLE savings_goal_expenses (
  id                         INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                       TEXT NOT NULL UNIQUE,
  goal_uuid                  TEXT NOT NULL REFERENCES savings_goals(uuid),
  label                      TEXT NOT NULL,
  amount_cents               INTEGER NOT NULL,
  currency                   TEXT NOT NULL,
  sort_order                 INTEGER NOT NULL DEFAULT 0,
  linked_category_uuid       TEXT, -- reserved for category/recurring linking
  linked_transaction_uuid    TEXT, -- reserved for future transaction evidence
  linked_recurring_uuid      TEXT, -- reserved for future recurring-expense entity
  deleted                    INTEGER NOT NULL DEFAULT 0,
  created_at                 TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at                 TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_savings_goal_expenses_goal
  ON savings_goal_expenses(goal_uuid, sort_order)
  WHERE deleted = 0;
```

Notes:
- Expense `currency` must match the Savings product currency.
- `amount_cents` is monthly and unsigned (`> 0`).
- The link columns are nullable and inactive in v1; they preserve a clean path
  for later mapping a manual expense line to real recurring evidence.

---

## 4. Appliers

### 4.1 `ProductApplier` extension

Extend [05](./05-products-and-ledger.md) `ProductApplier` to accept:

- `kind = "savings"`.
- Same common product fields as current accounts: `name`, `bank_code`,
  `currency`, optional `iban`, `opening_balance_cents`.
- Credit-card fields must be absent/null for Savings products.

Apply rules:
- `create`: validate common product fields; reject credit-card-only fields.
- `update`: `kind` and `currency` remain immutable.
- `delete`: tombstone product. The client should also tombstone the
  associated `savings_goal` and `savings_goal_expense` rows via ops.

### 4.2 `SavingsGoalApplier` (`kind = "savings_goal"`)

Payload:

```json
{ "uuid","product_uuid","name","buffer_months","target_date","target_horizon_months" }
```

Apply rules:
- `create`: referenced `product_uuid` exists, is not deleted, and is
  `kind = "savings"`; no other non-deleted goal exists for the product;
  `name` non-empty; `buffer_months > 0`; if present,
  `target_horizon_months > 0`; if present, `target_date` parses as an
  RFC3339 date. Insert.
- `update`: entity must exist and not be tombstoned; merge fields by LWW;
  `product_uuid` immutable; validate the same numeric/date invariants.
- `delete`: set `deleted = 1`.

### 4.3 `SavingsGoalExpenseApplier` (`kind = "savings_goal_expense"`)

Payload:

```json
{ "uuid","goal_uuid","label","amount_cents","currency","sort_order",
  "linked_category_uuid","linked_transaction_uuid","linked_recurring_uuid" }
```

Apply rules:
- `create`: referenced `goal_uuid` exists and is not deleted; goal product is
  `kind = "savings"`; `label` non-empty; `amount_cents > 0`; `currency`
  matches the Savings product currency; `sort_order >= 0`. Insert.
- `update`: entity must exist and not be tombstoned; merge fields by LWW;
  `goal_uuid` immutable; validate amount/currency/sort order.
- `delete`: set `deleted = 1`.

---

## 5. Derived values

All goal math is derived from the local projection so the feature works
offline (Architecture §9). Store cents; format only at render.

### 5.1 Monthly total

`monthly_total_cents = SUM(expense.amount_cents)` for non-deleted expense
lines belonging to the non-deleted goal.

### 5.2 Target

`target_cents = monthly_total_cents * buffer_months`.

If there are no expense lines, target is `0` and the UI prompts for monthly
expenses rather than showing the goal as funded.

### 5.3 Current saved

Use the existing product balance calculation from
[05 §5](./05-products-and-ledger.md):

`opening_balance_cents + Σ(posted in) - Σ(posted out) - Σ(posted fee)`.

Pending transactions are displayed separately and do not count toward current
saved. Reverted and deleted transactions are excluded.

### 5.4 Remaining and status

- `remaining_cents = max(target_cents - current_saved_cents, 0)`.
- `overfunded_cents = max(current_saved_cents - target_cents, 0)`.
- `progress_percent = 0` when target is `0`; otherwise clamp
  `current_saved_cents / target_cents * 100` to `0..100`.
- Status:
  - `not_ready`: no expense lines or `target_cents = 0`.
  - `building`: `current_saved_cents < target_cents`.
  - `funded`: `current_saved_cents = target_cents`.
  - `overfunded`: `current_saved_cents > target_cents`.

### 5.5 Suggested monthly contribution

When `remaining_cents > 0`, suggest a monthly contribution only if the user
has provided either `target_date` or `target_horizon_months`.

- If `target_date` is present: calculate whole calendar months from today's
  date to `target_date`, minimum `1`.
- Else use `target_horizon_months`.
- `suggested_monthly_contribution_cents =
  ceil(remaining_cents / months_to_target)`.

This is advisory only. It does not create transactions, transfers, scheduled
payments, or reminders in v1.

---

## 6. Frontend (`frontend/src`)

### 6.1 Dexie

Bump the local DB version and add projection tables:

```ts
savings_goals:         'uuid, product_uuid, deleted'
savings_goal_expenses: 'uuid, goal_uuid, sort_order, deleted'
```

`products` already exists; extend local product typing to include
`kind: 'savings'`.

### 6.2 Stores

- `useProductsStore.ts` — add `savingsProducts` getter and allow
  `kind = 'savings'` in create/update flows.
- `useSavingsStore.ts` — owns Savings goals and expense lines from Dexie:
  - `createSavingsProductWithGoal` appends a product op and goal op in one
    user flow.
  - `updateGoal`, `deleteGoal`.
  - `addExpenseLine`, `updateExpenseLine`, `deleteExpenseLine`,
    `reorderExpenseLines`.
  - derived selectors: `monthlyTotal`, `target`, `currentSaved`,
    `remaining`, `overfunded`, `progressPercent`, `status`,
    `suggestedMonthlyContribution`.
  - optimistic apply with rollback handlers for sync rejection.

### 6.3 Views (`src/views/Savings/`)

- Savings products appear in the Products list under a "Savings" group,
  showing current saved, target, and progress.
- `SavingsDetailView.vue` route `/savings/:uuid`:
  - header: goal name, current saved, target, remaining, progress, status.
  - contribution suggestion when available.
  - expense-line editor: label/type, monthly amount, reorder, delete.
  - buffer months control.
  - optional target date or target horizon control for contribution advice.
  - ledger table reusing the existing product ledger row/modal for transfers,
    interest, and manual corrections.
- `SavingsFormModal.vue`:
  - creates a `savings` product and its first goal in one flow.
  - fields: product name, bank, currency, optional IBAN/opening balance,
    buffer months, optional target horizon/date, initial expense lines.

### 6.4 UX rules

- Label the expense rows as monthly planning expenses, not ledger
  transactions.
- When the goal is overfunded, show the overfunded amount but do not prompt
  any automatic transfer.
- When the user removes all expense lines, keep the goal but show it as
  `not_ready`.
- Disable submit while appending ops; validate on submit.

---

## 7. API surface

| Route | Auth | Purpose |
| --- | --- | --- |
| `POST /api/sync/push` | session | Existing endpoint carries `product`, `savings_goal`, `savings_goal_expense`, and `transaction` ops. |
| `GET /api/sync/pull` | session | Existing endpoint replays accepted ops to clients. |

No bespoke Savings CRUD endpoints are added in v1. Reads come from the local
Dexie projection and writes flow through sync.

---

## 8. Tests

Backend:
- `ProductApplier`: create/update/delete `savings`; reject credit-card-only
  fields on Savings products; preserve immutable `kind`/`currency`.
- `SavingsGoalApplier`: create one goal for a Savings product; reject a
  second active goal; reject non-Savings products, empty name, invalid months,
  invalid horizon/date; tombstone delete.
- `SavingsGoalExpenseApplier`: create/update/delete expense lines; reject
  missing goal, empty label, non-positive amount, currency mismatch,
  negative sort order.
- Migration `000007_savings` applies on a fresh tenant DB.
- Sync idempotency for duplicate accepted `op_id` via the existing sync
  substrate tests.

Frontend (`vitest`):
- `useSavingsStore` optimistic create product + goal + expense lines and
  rollback on rejection.
- Derived math: monthly total, target, progress, remaining, overfunded,
  zero-expense `not_ready` state.
- Suggested monthly contribution from target date and target horizon.
- Product grouping includes Savings products.

E2E (Playwright):
- Login → create a Savings product → add mortgage/utilities/insurance/
  electricity expense lines → set 6 buffer months → add a transfer into the
  Savings ledger offline → reconnect → assert the goal, expenses, ledger
  balance, and progress converge across two clients.

---

## 9. Definition of done

1. `go build`/`vet`/`test` and `npm run build`/`lint`/`test` green.
2. A user can create a Savings product with one goal and monthly expense
   lines, fully offline.
3. Target, current saved, remaining amount, progress, funded/overfunded
   state, and monthly contribution suggestion compute correctly from local
   data.
4. Savings account transactions use the normal ledger and sync across
   devices.
5. Future linking fields are present and documented, but no automatic
   recurring-expense matching is implemented in v1.
6. Append the `features.md` row (Implemented left blank until shipped).
