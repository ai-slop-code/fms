-- Sync substrate: append-only operation log and per-device pull cursors
-- (03-sync-substrate §2). `seq` is the canonical total order; `op_id` makes
-- push idempotent on retry.
CREATE TABLE op_log (
  seq         INTEGER PRIMARY KEY AUTOINCREMENT, -- server-assigned order
  op_id       TEXT NOT NULL UNIQUE,              -- client UUID, idempotency key
  device_uuid TEXT NOT NULL,
  hlc         TEXT NOT NULL,                     -- hybrid logical clock
  entity_kind TEXT NOT NULL,
  entity_uuid TEXT NOT NULL,
  op_type     TEXT NOT NULL,                     -- 'create' | 'update' | 'delete'
  payload     TEXT NOT NULL,                     -- JSON (partial for update)
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_oplog_entity ON op_log(entity_kind, entity_uuid);

CREATE TABLE sync_cursors (
  device_uuid TEXT PRIMARY KEY,
  last_seq    INTEGER NOT NULL DEFAULT 0,
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
