-- Loans & mortgages (06-loans-and-mortgages §3). Adds loan/mortgage terms and
-- mortgage refix periods as sync-tracked projections, plus an additive ALTER to
-- transactions so loan payments carry a principal/interest split + payment type.
-- The `products` table gains the loan/mortgage kinds via the ProductApplier
-- (kind validation lives in code; no schema change needed for that).

CREATE TABLE loan_terms (
  id                 INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid               TEXT NOT NULL UNIQUE,            -- client-minted (sync)
  product_uuid       TEXT NOT NULL UNIQUE REFERENCES products(uuid),
  principal_cents    INTEGER NOT NULL,               -- original amount borrowed
  annual_rate_bps    INTEGER,                        -- fixed-rate loans; basis points (450 = 4.50%)
  term_months        INTEGER NOT NULL,
  start_date         TEXT NOT NULL,                  -- RFC3339 date
  amortization       TEXT NOT NULL DEFAULT 'annuity',-- 'annuity' | 'linear'
  payment_day        INTEGER,                        -- 1..28
  property_uuid      TEXT,                           -- reserved (net worth, task #4)
  deleted            INTEGER NOT NULL DEFAULT 0,     -- tombstone
  created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE loan_refix_periods (
  id                 INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid               TEXT NOT NULL UNIQUE,           -- client-minted (sync)
  product_uuid       TEXT NOT NULL REFERENCES products(uuid),
  from_date          TEXT NOT NULL,                  -- RFC3339 date
  to_date            TEXT NOT NULL,
  annual_rate_bps    INTEGER NOT NULL,
  deleted            INTEGER NOT NULL DEFAULT 0,     -- tombstone
  created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_refix_product ON loan_refix_periods(product_uuid, from_date) WHERE deleted = 0;

-- Loan payments are transactions on the loan product, with the split + type.
ALTER TABLE transactions ADD COLUMN loan_principal_cents INTEGER;   -- principal portion
ALTER TABLE transactions ADD COLUMN loan_interest_cents  INTEGER;   -- interest portion
ALTER TABLE transactions ADD COLUMN loan_payment_type    TEXT;      -- 'scheduled' | 'extra'
