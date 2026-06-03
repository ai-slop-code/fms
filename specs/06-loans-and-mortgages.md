# 06 — Loans & Mortgages

> Status: **Draft (for review)** · Track: **Feature** · Implements the
> loan/mortgage half of initial prompt task **#1**. Depends on:
> [01](./01-app-skeleton.md)–[04](./04-frontend-shell.md) and
> [05-products-and-ledger.md](./05-products-and-ledger.md) (reuses the
> `products` + `transactions` tables and the sync substrate). Feeds **task
> #4 (net worth)**, which owns aggregation. References: Architecture §4,
> §7, §9; [AI_Agent_Coding_Style.md](./AI_Agent_Coding_Style.md).

---

## 1. Purpose & scope

Add **`loan`** and **`mortgage`** product types with an amortization
engine, a **real payment ledger** (payments are transactions linked to the
loan), **extra/early repayments** that recompute payoff, and **refix**
(interest-rate change) periods for mortgages. Produce the schedule +
principal/interest breakdown and the current/average interest rate.

### 1.1 In scope

- Product kinds `loan`, `mortgage` (extends [05](./05-products-and-ledger.md) `products`).
- Loan terms: principal, rate, term, start date, **amortization method
  `annuity` or `linear`**, payment day.
- **Refix periods** (mortgage): list of `(from, to, annual_rate)`;
  recompute the remaining schedule at each refix; show **current** and
  **average** rate.
- **Payment ledger**: payments are `transaction` rows on the loan product
  with a principal/interest split; **extra/early repayments** supported and
  fold into payoff recomputation.
- **Amortization engine** (pure Go) + an online **schedule** endpoint
  returning the schedule, monthly payment, payoff date, total interest, and
  current outstanding.
- Optional **property link** (reserved `property_uuid`; the property
  product type itself belongs to net worth, task #4).

### 1.2 Out of scope

- **Net-worth aggregation** (cash + investments + property + debt total) →
  task #4 (decision F8). This spec computes a loan's schedule + outstanding
  only.
- **Property** product type → net worth (only a reserved FK column here).
- **Investment** product type → net worth.

### 1.3 Decisions locked (from spec review)

| Topic | Decision |
| --- | --- |
| Amortization | **Both `annuity` and `linear`** (linear enables flexible extra payments). |
| Loan = calc or ledger | **Both**: calculated schedule **and** a real payment ledger with linked payments. |
| Refix | List of `(from,to,rate)`; recompute remaining schedule at each refix; show current + average rate. |
| Extra repayments | Supported now; recompute payoff. |
| `loan` vs `mortgage` | Same engine; **mortgage** adds refix periods + optional property link; **loan** is fixed-rate. |
| Boundary | This spec computes schedule + outstanding; net-worth total stays task #4. |

---

## 2. Entity kinds & sync

- `loan_term` (1:1 with a loan/mortgage `product`) — sync-tracked.
- `loan_refix` (0..n per mortgage) — sync-tracked.
- Loan **payments reuse the `transaction` entity** from
  [05](./05-products-and-ledger.md) (on the loan product), extended with a
  principal/interest split and a payment type.
- The **amortization schedule is derived**, not stored — computed on demand
  by the engine. Schedule recomputation is an **online-only** operation
  (Architecture §7.4: "recomputations"); creating/editing terms, refixes,
  and payments works **offline** via ops.

Appliers registered with [03](./03-sync-substrate.md): `LoanTermApplier`,
`LoanRefixApplier`, and an **extension** of the existing
`TransactionApplier` to accept the new loan fields.

---

## 3. Tenant data model (`internal/migrate/tenant/000004_loans.up.sql`)

Adds loan kinds to products via new tables + an additive `ALTER` to
`transactions` (never edits the shipped [05](./05-products-and-ledger.md)
migration — house rule §2.4).

```sql
CREATE TABLE loan_terms (
  id                 INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid               TEXT NOT NULL UNIQUE,
  product_uuid       TEXT NOT NULL UNIQUE REFERENCES products(uuid),
  principal_cents    INTEGER NOT NULL,            -- original amount borrowed
  annual_rate_bps    INTEGER,                     -- fixed-rate loans; basis points (e.g. 450 = 4.50%)
  term_months        INTEGER NOT NULL,
  start_date         TEXT NOT NULL,               -- RFC3339 date
  amortization       TEXT NOT NULL DEFAULT 'annuity', -- 'annuity' | 'linear'
  payment_day        INTEGER,                     -- 1..28
  property_uuid      TEXT,                         -- reserved (net worth, task #4)
  deleted            INTEGER NOT NULL DEFAULT 0,
  created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE loan_refix_periods (
  id                 INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid               TEXT NOT NULL UNIQUE,
  product_uuid       TEXT NOT NULL REFERENCES products(uuid),
  from_date          TEXT NOT NULL,               -- RFC3339 date
  to_date            TEXT NOT NULL,
  annual_rate_bps    INTEGER NOT NULL,
  deleted            INTEGER NOT NULL DEFAULT 0,
  created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_refix_product ON loan_refix_periods(product_uuid, from_date) WHERE deleted = 0;

-- payments are transactions on the loan product, with the split + type:
ALTER TABLE transactions ADD COLUMN loan_principal_cents INTEGER;   -- principal portion
ALTER TABLE transactions ADD COLUMN loan_interest_cents  INTEGER;   -- interest portion
ALTER TABLE transactions ADD COLUMN loan_payment_type    TEXT;      -- 'scheduled' | 'extra'
```

Notes:
- `annual_rate_bps` on `loan_terms` is used for **fixed-rate loans**. For
  **mortgages** the effective rate comes from `loan_refix_periods` covering
  the payment date; `loan_terms.annual_rate_bps` may hold the initial rate
  as a fallback for dates before any refix.
- Rates are stored in **basis points** (integer) — no floats in the DB
  (house rule §2.1 spirit: exact integers).

---

## 4. Amortization engine (`internal/loan`)

Pure package, no HTTP/DB imports (mirrors `internal/crypto` isolation).
Operates on plain inputs so it is fully unit-testable.

```go
type Method string // "annuity" | "linear"

type RatePeriod struct { From, To time.Time; AnnualRateBps int }

type Inputs struct {
    PrincipalCents int64
    TermMonths     int
    StartDate      time.Time
    Method         Method
    PaymentDay     int
    Rates          []RatePeriod   // fixed loan => single open-ended period
    ExtraPayments  []ExtraPayment // {Date, AmountCents}
}

type ScheduleRow struct {
    Period           int
    Date             time.Time
    PaymentCents     int64
    PrincipalCents   int64
    InterestCents    int64
    ExtraCents       int64
    BalanceCents     int64
    AnnualRateBps    int
}

type Summary struct {
    MonthlyPaymentCents int64   // current scheduled payment
    PayoffDate          time.Time
    TotalInterestCents  int64
    CurrentOutstandingCents int64
    CurrentRateBps      int
    AverageRateBps      int     // time-weighted across the schedule
}

func BuildSchedule(in Inputs) (rows []ScheduleRow, sum Summary, err error)
```

Math rules:
- **Annuity**: monthly payment `M = P·r / (1 − (1+r)^−n)` where `r` =
  monthly rate (`annual_rate_bps/10000/12`), `n` = remaining months. At a
  **refix** boundary, recompute `M` on the **remaining balance** and
  **remaining term** at the new rate.
- **Linear**: fixed principal portion `P/n`; interest = `balance·r`;
  payment declines over time. Refix changes only the interest part.
- **Extra payment**: reduces outstanding principal on its date. Default
  behaviour: **keep the monthly payment, shorten the term** (earlier
  payoff). Document this explicitly in the engine.
- **Rounding**: compute in cents with banker's-rounding per period; the
  final period absorbs the rounding remainder so the balance lands exactly
  at 0.
- **Average rate**: time-weighted mean of the effective rate across the
  schedule periods.
- Validation: `TermMonths > 0`, `PrincipalCents > 0`, rate periods sorted
  and non-overlapping; return an error otherwise (consumed at the endpoint
  boundary).

---

## 5. Appliers

### 5.1 `LoanTermApplier` (`kind = "loan_term"`)
- `create`: `product_uuid` exists and is kind `loan`/`mortgage`;
  `principal_cents > 0`; `term_months > 0`; `amortization ∈
  {annuity,linear}`; `payment_day ∈ 1..28` when set. 1:1 — reject a second
  term for the same product.
- `update`: merge fields (LWW). `product_uuid` immutable.
- `delete`: tombstone.

### 5.2 `LoanRefixApplier` (`kind = "loan_refix"`)
- `create`: product is a `mortgage`; `from_date < to_date`;
  `annual_rate_bps ≥ 0`; reject overlap with an existing non-deleted refix
  for the same product.
- `update`/`delete`: merge / tombstone.

### 5.3 `TransactionApplier` extension (loan payments)
- When the target `product_uuid` is a `loan`/`mortgage`, accept the extra
  fields: `loan_principal_cents`, `loan_interest_cents` (must sum to
  `amount_cents` when both present), `loan_payment_type ∈
  {scheduled,extra}`. `direction` must be `out`.
- For non-loan products these fields must be absent (reject if present).

---

## 6. Schedule endpoint (online-only)

| Route | Auth | Purpose |
| --- | --- | --- |
| `GET /api/loans/{product_uuid}/schedule` | session | Compute + return schedule, summary, and rate breakdown. |

- Handler `getLoanSchedule`: loads `loan_terms`, `loan_refix_periods`, and
  the product's **posted** payments (for actual extra repayments) from the
  tenant DB, calls `internal/loan.BuildSchedule`, returns:
```json
{ "summary": { "monthly_payment_cents":…, "payoff_date":"…",
    "total_interest_cents":…, "current_outstanding_cents":…,
    "current_rate_bps":…, "average_rate_bps":… },
  "rows": [ { "period":1,"date":"…","payment_cents":…,"principal_cents":…,
    "interest_cents":…,"extra_cents":0,"balance_cents":…,"annual_rate_bps":… }, … ] }
```
- Online-only is acceptable per Architecture §7.4; the loan **inputs**
  (term, refixes, payments) are editable offline and the schedule
  recomputes on next reconnect/open.
- Audit not required (read-only, no privileged write).

---

## 7. Frontend (`frontend/src`)

### 7.1 Dexie (bump version)
```ts
loan_terms:         'uuid, product_uuid, deleted'
loan_refix_periods: 'uuid, product_uuid, from_date, deleted'
```
(`transactions` table already present; the extra loan columns ride along.)

### 7.2 Stores
- `useLoansStore.ts` — loan terms + refixes from Dexie; `setTerm`,
  `addRefix`, `editRefix`, `deleteRefix`, `recordPayment`,
  `recordExtraPayment` (ops + optimistic apply). Fetches the **schedule**
  via `GET /api/loans/:uuid/schedule` when **online**; caches the last
  schedule for offline display with a "computed at" timestamp + "stale
  while offline" indicator.

### 7.3 Views (`src/views/Loans/`)
- Loan/mortgage products surface in the [05](./05-products-and-ledger.md)
  Products list under a "Debt" group with current outstanding.
- `LoanDetailView.vue` (route `/loans/:uuid`):
  - header: outstanding, monthly payment, payoff date, **current rate** and
    **average rate** (mortgage), term progress.
  - **principal-vs-interest chart** over time (charting lib chosen here —
    first feature that needs charts, Architecture §2.2; document the
    choice).
  - refix editor (mortgage): list of periods with add/edit/delete; shows
    the rate timeline.
  - payment ledger: scheduled + extra payments (reuses the ledger row
    component); "Record payment" / "Record extra repayment" actions that
    set the principal/interest split (defaulted from the schedule, editable).
- `LoanFormModal.vue` — create a loan/mortgage product + its term in one
  flow (principal, rate or first refix, term, start date, amortization,
  payment day; optional property link disabled until task #4 ships).

### 7.4 Money/format
- Reuse `UiMoney`; rates rendered from bps (`450 → 4.50 %`) at the render
  boundary only.

---

## 8. Tests

Backend:
- `internal/loan` (pure, table-driven — the bulk of the testing):
  - annuity payment matches a known reference (e.g. 100 000 €, 4.5 %, 240 m).
  - linear schedule: declining payment, fixed principal portion.
  - refix mid-term recomputes payment on remaining balance/term; average
    rate is time-weighted.
  - extra payment shortens the term and reduces total interest; final
    balance lands exactly at 0 (rounding remainder absorbed).
  - validation errors (zero term, overlapping rate periods).
- Appliers (`httptest` + real tenant DB): `loan_term` 1:1 enforcement;
  refix overlap rejection; transaction loan-field acceptance only for loan
  products and principal+interest = amount check.
- `GET /api/loans/{uuid}/schedule` returns summary + rows for a seeded
  mortgage with one refix and one extra payment.
- Migration `000004_loans` applies on a fresh tenant DB (incl. the
  `ALTER TABLE` columns).

Frontend (`vitest`):
- `useLoansStore` optimistic add refix + rollback on rejection; schedule
  fetch cached and marked stale offline.
- rate-from-bps and outstanding formatting.

E2E (Playwright):
- Create a mortgage with a refix → record a scheduled payment offline →
  reconnect → schedule recomputes and outstanding decreases consistently
  across two clients.

---

## 9. Definition of done

1. `go build`/`vet`/`test` + `npm run build`/`lint`/`test` green; the
   `internal/loan` engine is covered by table-driven tests.
2. A user can create a loan and a mortgage (with refixes), record
   scheduled + extra payments offline, and see the schedule, payoff date,
   current/average rate, and principal-vs-interest chart online.
3. Outstanding + schedule recompute deterministically and converge across
   clients.
4. `property_uuid` reserved and documented for task #4 (net worth).
5. Append the `features.md` row (Implemented ✅).
