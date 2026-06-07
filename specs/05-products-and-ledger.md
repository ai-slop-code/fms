# 05 — Products & Transaction Ledger

> Status: **Draft (for review)** · Track: **Feature** · Implements initial
> prompt task **#1** (the ledger half). Depends on:
> [01](./01-app-skeleton.md), [02](./02-auth-and-tenancy.md),
> [03](./03-sync-substrate.md), [04](./04-frontend-shell.md). Sibling:
> [06-loans-and-mortgages.md](./06-loans-and-mortgages.md) (loan/mortgage
> product types). References: Architecture §4, §7, §8, §9;
> [AI_Agent_Coding_Style.md](./AI_Agent_Coding_Style.md).

---

## 1. Purpose & scope

Let a user create spending **products** (current account, credit card) and
keep a **manual transaction ledger** per product, fully **offline-first**
through the op-log. This is the first real domain feature and the data
foundation the later import, categorization, statistics, Sankey, salary,
and net-worth features build on.

### 1.1 In scope

- Product types **`current`** and **`credit_card`**.
- Bank **registry** (controlled list), seeded with **SLSP, Revolut, VUB**.
- Manual **transactions** (create / edit / soft-delete) via op-log.
- Per-product **ledger view** with running balance + filters.
- Computed values: product balance; credit-card statement balance,
  available credit, next due date.
- Sync **appliers** for `product` and `transaction` entity kinds.

### 1.2 Out of scope (owned elsewhere)

- **CSV/XLS import** (task #2) — its own later spec; the transaction model
  here is designed to receive imported rows (see §3.3 fields:
  `external_ref`, `dedup_hash`, `bank_category`, `counterparty_iban`).
- **Loan / mortgage** product types → [06](./06-loans-and-mortgages.md).
- **Categories & rules** (task #3) — only a nullable reserved
  `category_uuid` column is added here; no rules engine.
- **Transfers / Sankey** (task #5) — only a nullable reserved
  `transfer_group_uuid` column is added here; two-sided transfers are two
  independent transactions for now (per decision Q8).
- **Statistics / salary** (tasks #6, #11) — read from this ledger later.

### 1.3 Decisions locked (from spec review)

| Topic | Decision |
| --- | --- |
| Product types v1 | `current`, `credit_card` (loan/mortgage in [06](./06-loans-and-mortgages.md)). |
| Product fields | name, bank (registry FK), type, currency, IBAN, opening balance. |
| Bank field | Controlled registry; seed SLSP, Revolut, VUB. |
| Credit card | Full billing: `credit_limit`, `statement_day`, `due_day` → computed statement balance / available credit / next due date. |
| Amount model | **Explicit `direction` (`in`/`out`) + unsigned `amount_cents`**. |
| Status | `posted` / `pending` / `reverted`. |
| Balance | **Stored per transaction** (`balance_cents` nullable); product keeps `opening_balance_cents` to seed/compute when absent. |
| Delete | Soft-delete **tombstones** (sync-safe). |
| Currency | Single currency per product, no FX in the ledger. |
| Offline | Products + manual transactions fully offline; import online-only. |

---

## 2. Entity kinds & sync

Both entities are **sync-tracked** (Architecture §7). All mutations are
**ops** appended to the client outbox and applied server-side by registered
appliers — there are **no direct REST CRUD endpoints**; reads come from the
local Dexie projection hydrated via `/api/sync/pull` (Architecture §9).

- `entity_kind = "product"` → `ProductApplier`.
- `entity_kind = "transaction"` → `TransactionApplier`.

The bank registry is **reference data** (read-only, seeded by migration),
**not** sync-tracked.

---

## 3. Tenant data model (`internal/migrate/tenant/000003_products.up.sql`)

### 3.1 Banks (reference, seeded)

```sql
CREATE TABLE banks (
  code        TEXT PRIMARY KEY,   -- 'slsp' | 'revolut' | 'vub'
  name        TEXT NOT NULL,
  country     TEXT NOT NULL DEFAULT 'SK'
);
INSERT INTO banks(code,name,country) VALUES
  ('slsp','Slovenská sporiteľňa','SK'),
  ('revolut','Revolut','LT'),
  ('vub','VÚB banka','SK');
```

> Note: VÚB is seeded and the import spec now includes a sample-backed VÚB
> current-account parser based on the `.xls` export in `specs/trx_samples/`.

### 3.2 Products

```sql
CREATE TABLE products (
  id                  INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                TEXT NOT NULL UNIQUE,            -- client-minted (sync)
  kind                TEXT NOT NULL,                   -- 'current' | 'credit_card'
  name                TEXT NOT NULL,
  bank_code           TEXT NOT NULL REFERENCES banks(code),
  currency            TEXT NOT NULL,                   -- ISO-4217, e.g. 'EUR'
  iban                TEXT,
  opening_balance_cents INTEGER NOT NULL DEFAULT 0,
  -- credit-card only (NULL for current):
  credit_limit_cents  INTEGER,
  statement_day       INTEGER,                         -- 1..28
  due_day             INTEGER,                         -- 1..28
  deleted             INTEGER NOT NULL DEFAULT 0,      -- tombstone
  created_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_products_kind ON products(kind) WHERE deleted = 0;
```

### 3.3 Transactions

```sql
CREATE TABLE transactions (
  id                  INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                TEXT NOT NULL UNIQUE,            -- client-minted (sync)
  product_uuid        TEXT NOT NULL REFERENCES products(uuid),
  booked_at           TEXT NOT NULL,                   -- RFC3339 UTC (tx date/time)
  value_date          TEXT,                            -- RFC3339 UTC settled/value date (reserved; import)
  direction           TEXT NOT NULL,                   -- 'in' | 'out'
  amount_cents        INTEGER NOT NULL,                -- unsigned (> 0)
  currency            TEXT NOT NULL,                   -- must equal product.currency
  status              TEXT NOT NULL DEFAULT 'posted',  -- 'posted'|'pending'|'reverted'
  counterparty        TEXT,                            -- free text ("where it went")
  counterparty_iban   TEXT,
  description         TEXT,
  fee_cents           INTEGER NOT NULL DEFAULT 0,
  balance_cents       INTEGER,                         -- stored running balance if known (Revolut import only)
  bank_category       TEXT,                            -- bank-provided category (reserved; import)
  bank_tx_type        TEXT,                            -- bank transaction type string (reserved; import; transfer/category signal)
  category_uuid       TEXT,                            -- reserved for task #3 (no FK yet)
  transfer_group_uuid TEXT,                            -- reserved for task #5 (Sankey)
  external_ref        TEXT,                            -- bank reference (reserved; import)
  dedup_hash          TEXT,                            -- nullable strong import dedup token
  source              TEXT NOT NULL DEFAULT 'manual',  -- 'manual' | 'import'
  deleted             INTEGER NOT NULL DEFAULT 0,      -- tombstone
  created_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_tx_product_date ON transactions(product_uuid, booked_at) WHERE deleted = 0;
CREATE INDEX idx_tx_status ON transactions(status) WHERE deleted = 0;
CREATE UNIQUE INDEX idx_tx_dedup_active
  ON transactions(product_uuid, dedup_hash)
  WHERE dedup_hash IS NOT NULL AND deleted = 0;
```

Conventions: money in integer cents; timestamps RFC3339 UTC; booleans 0/1;
indexes on hot `WHERE` columns (house rule §2.4). `value_date`,
`bank_category`, `bank_tx_type`, `external_ref`, `dedup_hash` are nullable
and unused by this spec — added now so the import feature needs no migration
churn. They are sized against the real bank exports in `specs/trx_samples/`:
Revolut (`Type`, `Started`/`Completed Date`, `Fee`, `Balance`), SLSP
(`Typ transakcie`, `Kategória`, `IBAN partnera`, `Referenčné číslo`,
VS/SS/KS symbols), and VUB (`TRANSACTION TYPE`). `bank_tx_type` is the one
extra field present in **all three** exports and is the primary transfer /
category hint for tasks #3/#5. `dedup_hash` stays nullable and is only filled
when the later import feature has high-confidence row identity; weak matches
must not be auto-suppressed by storing a guessed dedup token.

> Import-format note (handled by task #2, not here): the three banks differ
> wildly — **Revolut** is UTF-8 CSV with `.` decimals and a running
> `Balance`; **SLSP** is UTF-16-LE, `;`-delimited, Slovak headers, comma
> decimals + space thousands (`1 000,00`), **no balance column**; **VUB**
> is a legacy **binary `.xls`** (BIFF, code page 1250) with a metadata
> preamble before a `DATE | TRANSACTION TYPE | DESCRIPTION | AMOUNT |
> CURRENCY` header, signed `- 7,00` / `+ 310,25` amounts, and **no balance
> column**. The model below is deliberately format-agnostic so all three
> map onto it. SLSP's separate VS/SS/KS symbols and VUB's embedded refs
> both fold into `description`/`external_ref`.

---

## 4. Appliers (`internal/store` + registered with [03](./03-sync-substrate.md) registry)

Per house rule §1, one file per aggregate: `internal/store/products.go`,
`internal/store/transactions.go`. Appliers live with the store (no HTTP).

### 4.1 `ProductApplier` (`kind = "product"`)

Payload (op `payload` JSON; partial on `update`):
```json
{ "uuid","kind","name","bank_code","currency","iban",
  "opening_balance_cents","credit_limit_cents","statement_day","due_day" }
```

Apply rules (validated inside the apply transaction; reject → reason
surfaced to client per [03 §5.1](./03-sync-substrate.md)):
- `create`: `kind ∈ {current, credit_card}`; `name` non-empty;
  `bank_code` exists in `banks`; `currency` is a 3-letter code;
  if `kind = credit_card` then `statement_day`/`due_day` ∈ `1..28` (when
  provided) and `credit_limit_cents ≥ 0` (when provided). `INSERT`.
- `update`: merge provided fields (field-level LWW by HLC,
  [03 §6](./03-sync-substrate.md)); `kind` and `currency` are
  **immutable** (reject change — would break existing transactions).
- `delete`: set `deleted = 1` (tombstone). Reject if the product still has
  non-deleted transactions? **No** — allow; transactions are independently
  tombstoned by the client. (Hard referential cleanup is the client's
  cascade via ops.)

### 4.2 `TransactionApplier` (`kind = "transaction"`)

Payload:
```json
{ "uuid","product_uuid","booked_at","direction","amount_cents","currency",
  "status","counterparty","counterparty_iban","description","fee_cents",
  "balance_cents","category_uuid","transfer_group_uuid" }
```

Apply rules:
- `create`: referenced `product_uuid` exists and is not deleted;
  `direction ∈ {in, out}`; `amount_cents > 0`; `fee_cents ≥ 0`;
  `currency == product.currency` (single-currency rule — reject mismatch);
  `status ∈ {posted, pending, reverted}` (default `posted`);
  `booked_at` parses as RFC3339. `source = 'manual'`. `INSERT`.
- `update`: entity must exist and not be tombstoned (reject update to a
  deleted tx); merge fields (field-level LWW); `product_uuid` and
  `currency` immutable.
- `delete`: set `deleted = 1`.

### 4.3 Store read methods (used by server tests / future server-side jobs)

```go
func (s *Store) ListProducts(ctx, includeDeleted bool) ([]Product, error)
func (s *Store) GetProduct(ctx, uuid string) (Product, error)        // store.ErrNotFound
func (s *Store) ListTransactions(ctx, productUUID string, f TxFilter) ([]Transaction, error)
func (s *Store) GetProduct...   // etc.
```

Reads return rich structs (no `map[string]any`). The **client** does its
own reads from Dexie; these server methods exist for tests and later
online-only features (import, statistics).

---

## 5. Computed values (frontend composables)

Derived on the client from the local projection (reads are offline,
Architecture §9). House rule: compute at render, store cents.

- **Product balance** (`useProductBalance`):
  `opening_balance_cents + Σ(posted in) − Σ(posted out) − Σ(posted fee)`.
  `pending` shown separately as "pending"; `reverted` excluded.
- **Running balance** in the ledger: **computing incrementally from the
  opening balance in `booked_at` order is the primary path** — only
  Revolut exports a per-row `Balance`, while SLSP and VUB do not. Use a
  stored `balance_cents` when present (Revolut import) as a cross-check /
  display value, otherwise always compute.
- **Credit card** (`useCreditCardSummary`):
  - current outstanding = balance computed as above (negative = owed).
  - available credit = `credit_limit_cents − outstanding`.
  - next statement date / next due date computed from `statement_day` /
    `due_day` relative to "today" (rolling to next month; clamp to 28).
  - current statement balance = Σ of transactions since the last
    `statement_day`.

---

## 6. Frontend (`frontend/src`)

### 6.1 Dexie (bump `src/db` version)

Add projection tables (hydrated by sync pull; mutated optimistically on
write):
```ts
products:     'uuid, kind, bank_code, deleted'
transactions: 'uuid, product_uuid, booked_at, status, deleted, [product_uuid+booked_at]'
banks:        'code'   // populated from a one-time read (see §6.4)
```

### 6.2 Stores

- `useProductsStore.ts` — reads products from Dexie; `createProduct`,
  `updateProduct`, `deleteProduct` append ops to the outbox + optimistic
  local apply (Architecture §9). Provides `currentAccounts`, `creditCards`
  getters.
- `useLedgerStore.ts` — per-product transactions from Dexie with filtering;
  `addTransaction`, `editTransaction`, `deleteTransaction` (op + optimistic
  apply); rollback callback for sync rejections.

Both register their rollback handlers with the sync engine
([04 §4.2](./04-frontend-shell.md)).

### 6.3 Views (`src/views/Products/`)

- `ProductsListView.vue` — grouped by kind (current / credit card),
  shows name, bank, balance (`UiMoney`), credit-card available credit
  badge; "Add product" → `ProductFormModal`.
- `ProductFormModal.vue` — create/edit; fields per §3.2; bank `UiSelect`
  from `banks`; credit-card fields shown only when `kind = credit_card`;
  validate on submit, disable in-flight (house rule §3.4).
- `ProductLedgerView.vue` — route `/products/:uuid`; the ledger:
  - columns: date, direction (in/out badge), counterparty/description,
    amount (`UiMoney`, coloured by direction), status badge, running
    balance.
  - filters: date range, direction, status, text search on
    counterparty/description; newest-first; paginated from Dexie.
  - "Add transaction" → `TransactionFormModal`.
  - credit-card header card: available credit, current statement balance,
    next due date.
- `TransactionFormModal.vue` — create/edit a manual transaction; fields:
  date, direction, amount, status, counterparty, description, fee.

### 6.4 Banks list

- Reference data isn't synced; the frontend fetches it once via a tiny
  read endpoint `GET /api/reference/banks` (online), caches into Dexie
  `banks`, and works offline thereafter. (This is the single read-only
  REST endpoint this feature adds; it carries no tenant financial data.)

### 6.5 Routing & nav

- Add "Products" to the app shell nav; default authenticated landing can
  remain the dashboard placeholder (statistics fill it later).

---

## 7. API surface added by this feature

| Route | Auth | Purpose |
| --- | --- | --- |
| `GET /api/reference/banks` | session | Read-only bank registry (§6.4). |
| `POST /api/sync/push` | session | (existing) carries `product` + `transaction` ops via the new appliers. |
| `GET /api/sync/pull` | session | (existing) replays product/transaction ops to the client. |

No bespoke product/transaction CRUD endpoints — mutations flow through
sync (Architecture §7, §9).

---

## 8. Tests

Backend (`internal/store`, `httptest` with real tenant DB + registered
appliers; no mocks — house rule §2.5):
- `ProductApplier`: create current + credit card; reject unknown
  `bank_code`, bad `kind`, `statement_day` out of range; immutable
  `currency`/`kind` on update; delete tombstones.
- `TransactionApplier`: create posted/pending; reject `amount_cents ≤ 0`,
  bad `direction`, currency mismatch, unknown product, update of a
  tombstoned tx; delete tombstones; duplicate `op_id` idempotent (via [03](./03-sync-substrate.md)).
- `GET /api/reference/banks` returns the three seeded banks.
- Migration `000003_products` applies on a fresh tenant DB.

Frontend (`vitest`):
- `useProductsStore` create appends an op + optimistic Dexie row; rejection
  rolls back.
- `useLedgerStore` filtering + newest-first ordering; add tx optimistic.
- `useProductBalance` / `useCreditCardSummary` math (table-driven incl.
  pending excluded, reverted excluded, fee subtracted, due-date rollover).
- `UiMoney` formatting of cents + currency + direction colour.

E2E (Playwright, offline-first per house rule §3.6):
- Login → create a current account → go **offline** → add two
  transactions → reconnect → assert local and server projections converge
  (pull on a second device/context shows the same ledger).

---

## 9. Definition of done

1. `go build`/`vet`/`test` and `npm run build`/`lint`/`test` green.
2. A user can create current/credit-card products and a manual ledger,
   fully offline, with correct balances and credit-card summary.
3. Product/transaction ops round-trip through push/pull and converge
   across two clients (e2e).
4. Reserved import/category/transfer columns exist and are documented for
   the downstream specs.
5. Append the `features.md` row (Implemented ✅).
