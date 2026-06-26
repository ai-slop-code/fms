# 08 — Import Repair & Debt Overview

> Status: **Draft (for review)** · Track: **Follow-up feature** · Extends
> [06-loans-and-mortgages.md](./06-loans-and-mortgages.md) and
> [07-transaction-file-imports.md](./07-transaction-file-imports.md).
> Depends on [04-frontend-shell.md](./04-frontend-shell.md),
> [05-products-and-ledger.md](./05-products-and-ledger.md),
> [06-loans-and-mortgages.md](./06-loans-and-mortgages.md), and
> [07-transaction-file-imports.md](./07-transaction-file-imports.md).
> References: Architecture §7, §8, §9, §11, §12;
> [AI_Agent_Coding_Style.md](./AI_Agent_Coding_Style.md).

---

## 1. Purpose & scope

Close three user-visible gaps in the already implemented loans/imports work:

1. Transaction-import preview shows aggregate warnings/rejections, but the
   workflow is still effectively read-only. Users need row-level reasons and a
   way to repair broken rows inside FMS before committing.
2. The Products "Debt" group currently lists only the bank and product kind.
   It must expose the debt summary fields users actually need for day-to-day
   review.
3. Mortgage refix editing exists, but there is no historical overview showing
   what each previous rate period meant in months, payment size, and
   principal/interest totals.

This spec is intentionally a **follow-up** to existing features, not a rewrite.
It keeps the current import/parser model and the current amortization engine,
then adds the missing repair and summary surfaces on top.

### 1.1 In scope

- Row-level transaction import review for **all supported import types** from
  [07-transaction-file-imports.md](./07-transaction-file-imports.md).
- Inline repair of staged import rows before or after an initial commit.
- Persistent row-level reasons for `warning`, `duplicate`, and `reject`
  outcomes, visible in preview and history.
- Partial import commits with explicit carry-forward of unresolved rows. No row
  may disappear silently.
- Debt-card summary fields in the Products list for `loan` and `mortgage`
  products.
- Mortgage refix history overview in the loan detail UI, showing both planned
  schedule totals and actual booked-payment totals.

### 1.2 Out of scope

- New parser families, new bank exports, or broader import-format support.
- Bulk CSV/XLS editing outside the staged import flow.
- Changes to the amortization math rules from
  [06-loans-and-mortgages.md](./06-loans-and-mortgages.md).
- Auto-categorization, auto-repair, or AI-assisted field suggestion.
- New debt product kinds beyond `loan` and `mortgage`.

### 1.3 Decisions locked

| Topic | Decision |
| --- | --- |
| Import repair model | **Inline staged-row edits** inside FMS. |
| Import coverage | Applies to **all currently supported transaction import types**, not only current accounts. |
| Commit policy | **Partial commit is allowed**, but unresolved rows remain explicit pending items in the run history. Nothing is silently skipped or discarded. |
| Editable import fields | `booked_at`, `direction`, `amount_cents`, `counterparty`, `description`, `bank_tx_type`. |
| Debt “interest date” meaning | Use the **current refix end date**: the day until which the current mortgage rate remains in force. |
| Next installment source | Derive from the **next unpaid amortization schedule row**. |
| Refix overview basis | Show **both** computed-schedule totals and actual booked-payment totals. |
| Refix overview metrics | Show period dates, annual rate, months in effect, scheduled payment, planned principal/interest, and actual principal/interest. |

---

## 2. Current implementation gaps being fixed

### 2.1 Transaction imports

The current import stack already stores:

- run-level warning counts,
- row-level `decision`, `decision_reason`, and `parse_warnings`,
- staged preview rows in `import_run_rows`.

However, the current UX still has these limitations:

- preview defaults to a sample subset and does not lead the user directly to
  the rows needing attention;
- warnings/rejections are visible only as passive text, not as a repair queue;
- users cannot correct a staged row and re-run validation;
- commit skips `reject` rows and closes the run instead of keeping unresolved
  rows as a first-class follow-up workflow.

### 2.2 Debt cards

The current Products debt group does not surface the loan information users
need at a glance. It lacks:

- original principal,
- current outstanding amount,
- current refix end date,
- next installment date.

### 2.3 Refix history

The current loan detail view supports:

- loan-term editing,
- refix create/edit/delete,
- schedule summary,
- payment ledger.

It does **not** summarize what each prior refix period contributed in payment
terms. Users cannot answer "how long was I on that rate" or "how much principal
and interest did I pay during that refix" without manually reading the schedule.

---

## 3. Transaction import repair

### 3.1 User goals

Users must be able to:

1. see exactly which staged rows need attention;
2. understand the row-specific reason for every warning/rejection/duplicate;
3. fix supported fields inside FMS;
4. revalidate the edited row immediately;
5. commit valid rows now and return later for unresolved rows without losing
   visibility.

### 3.2 UX flow

#### 3.2.1 Preview workspace

The import modal becomes a small review workspace rather than a static preview.

Required behaviour:

- Always show summary counts for `ready`, `duplicate`, `needs review`, and
  `already imported`.
- Provide filters: `All`, `Needs review`, `Ready`, `Duplicates`, `Edited`.
- Default to `Needs review` whenever at least one row is rejected or carries a
  parse warning.
- Show every row with a stable status badge and a human-readable reason block.
- Distinguish between:
  - `duplicate`: not imported because a strong identity already exists;
  - `reject`: cannot currently be imported;
  - `warning`: importable, but with user-visible caveats.

#### 3.2.2 Row repair

Each staged row exposes an `Edit` action that opens an inline form or side
panel. v1 editing is limited to:

- booked date,
- direction,
- amount,
- counterparty,
- description,
- bank transaction type.

Required behaviour:

- Saving edits rewrites the staged row only; it does **not** touch
  `transactions` yet.
- The backend re-runs row validation, recomputes any affected
  fingerprint/dedup state, and returns the updated `decision`, `decision_reason`,
  and `parse_warnings`.
- The UI must clearly mark rows that differ from the original parsed values.
- A `Reset to parsed values` action restores the original row payload and
  revalidates it.

#### 3.2.3 Commit and follow-up

Commit rules for this follow-up feature:

- `import` rows are written to `transactions` and `op_log`.
- `duplicate` rows remain visible but are not written again.
- `reject` rows remain attached to the same import run for later repair.
- Commit is allowed when at least one row is currently importable.
- After commit:
  - if unresolved `reject` rows remain, the run enters `partial` status and can
    be reopened and committed again later;
  - if no unresolved rows remain, the run enters `committed` status.

This preserves the user's requirement that no transaction vanishes from the
workflow, while still allowing progress on valid rows.

### 3.3 Backend changes

#### 3.3.1 Tenant migration (`internal/migrate/tenant/000006_import_repairs.up.sql`)

Additive schema only.

```sql
ALTER TABLE import_runs ADD COLUMN resolved_rows INTEGER NOT NULL DEFAULT 0;
ALTER TABLE import_runs ADD COLUMN pending_rows  INTEGER NOT NULL DEFAULT 0;

ALTER TABLE import_run_rows ADD COLUMN original_row_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE import_run_rows ADD COLUMN edited_fields_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE import_run_rows ADD COLUMN edited_at TEXT;
ALTER TABLE import_run_rows ADD COLUMN validated_at TEXT;

CREATE INDEX idx_import_rows_pending ON import_run_rows(run_uuid, decision, edited_at);
```

Notes:

- `original_row_json` preserves the parser-produced row for reset/audit.
- The normalized columns on `import_run_rows` remain the working copy used by
  validation and commit.
- Run status gains a new value: `partial`.

#### 3.3.2 Service/API changes

New and changed behaviour:

- Extend `GET /api/imports/transactions/{run_uuid}` so the full run response can
  power filters, edited-state markers, and pending counts.
- Add `PATCH /api/imports/transactions/{run_uuid}/rows/{row_index}`.
  Request body accepts only the editable fields listed in §1.3.
- Add `POST /api/imports/transactions/{run_uuid}/rows/{row_index}/reset`.
- Allow `POST /api/imports/transactions/{run_uuid}/commit` for runs in
  `preview` or `partial` state.
- Return updated run counts after every row edit/reset and after every commit.

Validation rules:

- Edited fields still pass through the same normalization/validation rules as
  parser output.
- A row may move between `reject`, `duplicate`, and `import` on edit.
- Duplicate detection remains deterministic; user edits are not an override
  mechanism.
- Unsupported fields stay immutable in v1.

### 3.4 Frontend changes

- Upgrade the import modal into a review surface with:
  - row filters,
  - row edit action,
  - clear per-row reason display,
  - visual marking for edited rows,
  - re-openable `partial` runs in history.
- When a run is `partial`, the history badge and row counts must make that
  state obvious.
- Preview no longer stops at a 25-row sample in the error path; rows needing
  attention must be directly reachable without forcing the user to infer what
  failed.

### 3.5 Acceptance criteria

- A rejected row shows the exact reason that blocked import.
- A warned row shows the exact warning text on that specific row.
- Editing a row updates its status/reason without recreating the whole run.
- Committing a run with both valid and rejected rows imports only valid rows and
  leaves the rejected rows visible in the same run.
- A later edit can turn a previously rejected row into an importable row and a
  subsequent commit imports it into the same tenant ledger.

---

## 4. Debt summary cards

### 4.1 Required card fields

The Products list `Debt` group must show, for every loan/mortgage card:

- `Total principal` — `loan_terms.principal_cents`.
- `Outstanding` — current outstanding from the latest schedule summary.
- `Rate valid until` — current refix end date for mortgages; `—` for fixed-rate
  loans without refix periods.
- `Next installment` — next unpaid amortization schedule row date.

This replaces the current minimal card body that only shows bank + type.

### 4.2 Source of truth

- Principal comes from the stored loan term.
- Outstanding and next installment come from the server-computed schedule.
- `Rate valid until` is derived from the refix period covering today; if no
  current period covers today, use the next future refix period; otherwise `—`.

### 4.3 API/store impact

Extend the loan schedule summary payload to include:

```json
{
  "original_principal_cents": 12000000,
  "current_outstanding_cents": 10924000,
  "next_installment_date": "2026-07-15",
  "current_refix_end_date": "2028-05-31"
}
```

Notes:

- This extends the existing `GET /api/loans/{product_uuid}/schedule` response
  instead of introducing a second debt-summary endpoint.
- The Products view may reuse the existing loan store and cached schedule model;
  stale/offline schedule behaviour remains acceptable as long as the UI signals
  it consistently.

### 4.4 Acceptance criteria

- Every debt card shows principal and outstanding in product currency.
- Mortgage cards show the current rate-valid-until date.
- Fixed-rate loan cards show `—` in that field rather than an invented date.
- Next installment matches the first future schedule row date.

---

## 5. Mortgage refix history overview

### 5.1 Purpose

When a user adds refix periods, the loan detail page must summarize each refix
window as a financially meaningful segment, not only as `(from, to, rate)`.

### 5.2 Overview model

For each mortgage refix period, show one row/card with:

- `From`
- `To`
- `Rate`
- `Months in effect`
- `Scheduled payment`
- `Planned principal`
- `Planned interest`
- `Actual principal paid`
- `Actual interest paid`

Computation rules:

- `Months in effect`: count schedule rows whose `date` falls within the refix
  window.
- `Scheduled payment`: use the scheduled payment amount from the first schedule
  row within that refix window.
- `Planned principal` / `planned interest`: sum schedule rows within the refix
  window.
- `Actual principal paid` / `actual interest paid`: sum booked loan-payment
  transactions whose `booked_at` falls within the same window.
- Extra repayments count toward actual principal paid.

### 5.3 Current and future periods

- Past refix periods show full planned totals and full actual totals.
- The current refix period shows totals-to-date on the actual side.
- Future refix periods show planned values with zero actuals.

### 5.4 Backend/API changes

Extend the schedule response with a derived `refix_overview` array:

```json
[
  {
    "from_date": "2024-06-01",
    "to_date": "2027-05-31",
    "annual_rate_bps": 390,
    "months_in_effect": 36,
    "scheduled_payment_cents": 63265,
    "planned_principal_cents": 1482300,
    "planned_interest_cents": 792540,
    "actual_principal_cents": 1500000,
    "actual_interest_cents": 781200
  }
]
```

This is derived data only; it is not stored as a separate table.

### 5.5 Frontend changes

- Keep the existing editable refix table.
- Add a second section, `Refix overview`, directly below it.
- Highlight the current refix row.
- Use the same money/date formatting primitives as the rest of the loan page.

### 5.6 Acceptance criteria

- After a user adds at least one refix period, the detail view shows the
  financial summary for each refix period.
- The overview changes when refix dates/rates are edited.
- The overview also changes when loan payments are recorded.
- The schedule and refix overview remain read-only derived data; editing still
  happens only through term/refix/payment actions.

---

## 6. Testing & verification

### 6.1 Backend

- Service tests for row edit, reset, revalidation, partial commit, and repeated
  commit on the same run.
- Schedule endpoint tests for the new summary fields and `refix_overview`.
- Store/migration tests covering the new `partial` run lifecycle.

### 6.2 Frontend

- Modal tests for filters, row reason rendering, row editing, reset, and
  partial-run history display.
- Products list tests for the new debt-card fields.
- Loan detail tests for the refix overview planned/actual rendering.

### 6.3 E2E

- Import a file with at least one rejected row, repair it in the UI, and commit
  it successfully.
- Partially commit a run, reopen it later, repair the remaining row, and finish
  the run.
- Verify that a mortgage card shows principal, outstanding, rate-valid-until,
  and next installment.
- Verify that refix edits update the refix overview.