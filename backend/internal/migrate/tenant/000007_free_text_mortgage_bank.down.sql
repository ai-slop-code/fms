PRAGMA foreign_keys = OFF;

CREATE TABLE products_old (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                  TEXT NOT NULL UNIQUE,
  kind                  TEXT NOT NULL,
  name                  TEXT NOT NULL,
  bank_code             TEXT NOT NULL REFERENCES banks(code),
  currency              TEXT NOT NULL,
  iban                  TEXT,
  opening_balance_cents INTEGER NOT NULL DEFAULT 0,
  credit_limit_cents    INTEGER,
  statement_day         INTEGER,
  due_day               INTEGER,
  deleted               INTEGER NOT NULL DEFAULT 0,
  created_at            TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at            TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

INSERT INTO products_old (
  id, uuid, kind, name, bank_code, currency, iban, opening_balance_cents,
  credit_limit_cents, statement_day, due_day, deleted, created_at, updated_at
)
SELECT
  id, uuid, kind, name,
  CASE WHEN bank_code IN (SELECT code FROM banks) THEN bank_code ELSE 'slsp' END,
  currency, iban, opening_balance_cents, credit_limit_cents, statement_day,
  due_day, deleted, created_at, updated_at
FROM products;

DROP TABLE products;
ALTER TABLE products_old RENAME TO products;
CREATE INDEX idx_products_kind ON products(kind) WHERE deleted = 0;

PRAGMA foreign_keys = ON;
