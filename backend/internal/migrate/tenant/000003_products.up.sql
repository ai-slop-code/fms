-- Products & transaction ledger (05-products-and-ledger §3). Banks are
-- read-only reference data seeded here; products and transactions are
-- sync-tracked projections mutated by their appliers.

CREATE TABLE banks (
  code        TEXT PRIMARY KEY,   -- 'slsp' | 'revolut' | 'vub'
  name        TEXT NOT NULL,
  country     TEXT NOT NULL DEFAULT 'SK'
);
INSERT INTO banks(code,name,country) VALUES
  ('slsp','Slovenská sporiteľňa','SK'),
  ('revolut','Revolut','LT'),
  ('vub','VÚB banka','SK');

CREATE TABLE products (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                  TEXT NOT NULL UNIQUE,            -- client-minted (sync)
  kind                  TEXT NOT NULL,                   -- 'current' | 'credit_card'
  name                  TEXT NOT NULL,
  bank_code             TEXT NOT NULL REFERENCES banks(code),
  currency              TEXT NOT NULL,                   -- ISO-4217, e.g. 'EUR'
  iban                  TEXT,
  opening_balance_cents INTEGER NOT NULL DEFAULT 0,
  -- credit-card only (NULL for current):
  credit_limit_cents    INTEGER,
  statement_day         INTEGER,                         -- 1..28
  due_day               INTEGER,                         -- 1..28
  deleted               INTEGER NOT NULL DEFAULT 0,      -- tombstone
  created_at            TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at            TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_products_kind ON products(kind) WHERE deleted = 0;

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
  bank_tx_type        TEXT,                            -- bank transaction type string (reserved; import)
  category_uuid       TEXT,                            -- reserved for task #3 (no FK yet)
  transfer_group_uuid TEXT,                            -- reserved for task #5 (Sankey)
  external_ref        TEXT,                            -- bank reference (reserved; import)
  dedup_hash          TEXT,                            -- reserved; import idempotency
  source              TEXT NOT NULL DEFAULT 'manual',  -- 'manual' | 'import'
  deleted             INTEGER NOT NULL DEFAULT 0,      -- tombstone
  created_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_tx_product_date ON transactions(product_uuid, booked_at) WHERE deleted = 0;
CREATE INDEX idx_tx_status ON transactions(status) WHERE deleted = 0;
CREATE INDEX idx_tx_dedup ON transactions(product_uuid, dedup_hash);
