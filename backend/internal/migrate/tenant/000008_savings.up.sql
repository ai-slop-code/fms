CREATE TABLE savings_goals (
  id                         INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                       TEXT NOT NULL UNIQUE,
  product_uuid               TEXT NOT NULL UNIQUE REFERENCES products(uuid),
  name                       TEXT NOT NULL,
  buffer_months              INTEGER NOT NULL,
  target_date                TEXT,
  target_horizon_months      INTEGER,
  deleted                    INTEGER NOT NULL DEFAULT 0,
  created_at                 TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at                 TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_savings_goals_product
  ON savings_goals(product_uuid)
  WHERE deleted = 0;

CREATE TABLE savings_goal_expenses (
  id                         INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                       TEXT NOT NULL UNIQUE,
  goal_uuid                  TEXT NOT NULL REFERENCES savings_goals(uuid),
  label                      TEXT NOT NULL,
  amount_cents               INTEGER NOT NULL,
  currency                   TEXT NOT NULL,
  sort_order                 INTEGER NOT NULL DEFAULT 0,
  linked_category_uuid       TEXT,
  linked_transaction_uuid    TEXT,
  linked_recurring_uuid      TEXT,
  deleted                    INTEGER NOT NULL DEFAULT 0,
  created_at                 TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at                 TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_savings_goal_expenses_goal
  ON savings_goal_expenses(goal_uuid, sort_order)
  WHERE deleted = 0;
