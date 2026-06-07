CREATE TABLE import_runs (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                  TEXT NOT NULL UNIQUE,
  product_uuid          TEXT NOT NULL REFERENCES products(uuid),
  file_name             TEXT NOT NULL,
  file_ext              TEXT,
  mime_type             TEXT,
  file_sha256           TEXT NOT NULL,
  detected_format_key   TEXT,
  detected_bank_code    TEXT,
  detected_product_kind TEXT,
  detector_status       TEXT NOT NULL,
  confidence            TEXT NOT NULL,
  status                TEXT NOT NULL,
  total_rows            INTEGER NOT NULL DEFAULT 0,
  import_rows           INTEGER NOT NULL DEFAULT 0,
  duplicate_rows        INTEGER NOT NULL DEFAULT 0,
  rejected_rows         INTEGER NOT NULL DEFAULT 0,
  warning_count         INTEGER NOT NULL DEFAULT 0,
  warnings_json         TEXT NOT NULL DEFAULT '[]',
  stored_file_path      TEXT,
  file_purge_at         TEXT NOT NULL,
  file_purged_at        TEXT,
  history_purge_at      TEXT NOT NULL,
  uploaded_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  committed_at          TEXT,
  updated_at            TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_import_runs_product ON import_runs(product_uuid, uploaded_at DESC);
CREATE INDEX idx_import_runs_history_purge ON import_runs(history_purge_at);
CREATE INDEX idx_import_runs_file_sha ON import_runs(product_uuid, file_sha256);
CREATE UNIQUE INDEX idx_import_runs_committed_file
  ON import_runs(product_uuid, file_sha256)
  WHERE status = 'committed';

CREATE TABLE import_run_rows (
  id                   INTEGER PRIMARY KEY AUTOINCREMENT,
  run_uuid             TEXT NOT NULL REFERENCES import_runs(uuid) ON DELETE CASCADE,
  row_index            INTEGER NOT NULL,
  booked_at            TEXT,
  value_date           TEXT,
  direction            TEXT,
  amount_cents         INTEGER,
  currency             TEXT,
  status               TEXT,
  counterparty         TEXT,
  counterparty_iban    TEXT,
  description          TEXT,
  fee_cents            INTEGER,
  balance_cents        INTEGER,
  bank_category        TEXT,
  bank_tx_type         TEXT,
  external_ref         TEXT,
  source_fingerprint   TEXT,
  dedup_hash           TEXT,
  dedup_strength       TEXT NOT NULL DEFAULT 'none',
  decision             TEXT NOT NULL,
  decision_reason      TEXT,
  parse_warnings_json  TEXT NOT NULL DEFAULT '[]',
  transaction_uuid     TEXT
);
CREATE INDEX idx_import_rows_run ON import_run_rows(run_uuid, row_index);
CREATE INDEX idx_import_rows_decision ON import_run_rows(run_uuid, decision);

CREATE UNIQUE INDEX idx_tx_dedup_active
  ON transactions(product_uuid, dedup_hash)
  WHERE dedup_hash IS NOT NULL AND deleted = 0;