DROP INDEX IF EXISTS idx_import_rows_pending;

ALTER TABLE import_run_rows DROP COLUMN validated_at;
ALTER TABLE import_run_rows DROP COLUMN edited_at;
ALTER TABLE import_run_rows DROP COLUMN edited_fields_json;
ALTER TABLE import_run_rows DROP COLUMN original_row_json;

ALTER TABLE import_runs DROP COLUMN pending_rows;
ALTER TABLE import_runs DROP COLUMN resolved_rows;