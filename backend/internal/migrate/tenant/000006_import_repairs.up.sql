ALTER TABLE import_runs ADD COLUMN resolved_rows INTEGER NOT NULL DEFAULT 0;
ALTER TABLE import_runs ADD COLUMN pending_rows INTEGER NOT NULL DEFAULT 0;

ALTER TABLE import_run_rows ADD COLUMN original_row_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE import_run_rows ADD COLUMN edited_fields_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE import_run_rows ADD COLUMN edited_at TEXT;
ALTER TABLE import_run_rows ADD COLUMN validated_at TEXT;

CREATE INDEX idx_import_rows_pending ON import_run_rows(run_uuid, decision, edited_at);