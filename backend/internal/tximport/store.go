package tximport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound reports a missing import run.
var ErrNotFound = errors.New("tximport: not found")

// ImportRun stores preview/commit metadata for one uploaded file.
type ImportRun struct {
	UUID                string   `json:"uuid"`
	ProductUUID         string   `json:"product_uuid"`
	FileName            string   `json:"file_name"`
	FileExt             string   `json:"file_ext,omitempty"`
	MimeType            string   `json:"mime_type,omitempty"`
	FileSHA256          string   `json:"file_sha256"`
	DetectedFormatKey   string   `json:"detected_format_key,omitempty"`
	DetectedBankCode    string   `json:"detected_bank_code,omitempty"`
	DetectedProductKind string   `json:"detected_product_kind,omitempty"`
	DetectorStatus      string   `json:"detector_status"`
	Confidence          string   `json:"confidence"`
	Status              string   `json:"status"`
	TotalRows           int      `json:"total_rows"`
	ResolvedRows        int      `json:"resolved_rows"`
	PendingRows         int      `json:"pending_rows"`
	ImportRows          int      `json:"import_rows"`
	DuplicateRows       int      `json:"duplicate_rows"`
	RejectedRows        int      `json:"rejected_rows"`
	WarningCount        int      `json:"warning_count"`
	Warnings            []string `json:"warnings"`
	StoredFilePath      string   `json:"-"`
	FilePurgeAt         string   `json:"file_purge_at"`
	FilePurgedAt        *string  `json:"file_purged_at,omitempty"`
	HistoryPurgeAt      string   `json:"history_purge_at"`
	UploadedAt          string   `json:"uploaded_at"`
	CommittedAt         *string  `json:"committed_at,omitempty"`
	UpdatedAt           string   `json:"updated_at"`
}

// ImportRunRow stores one staged preview row and its decision.
type ImportRunRow struct {
	RowIndex          int      `json:"row_index"`
	BookedAt          *string  `json:"booked_at,omitempty"`
	ValueDate         *string  `json:"value_date,omitempty"`
	Direction         *string  `json:"direction,omitempty"`
	AmountCents       *int64   `json:"amount_cents,omitempty"`
	Currency          *string  `json:"currency,omitempty"`
	Status            *string  `json:"status,omitempty"`
	Counterparty      *string  `json:"counterparty,omitempty"`
	CounterpartyIBAN  *string  `json:"counterparty_iban,omitempty"`
	Description       *string  `json:"description,omitempty"`
	FeeCents          *int64   `json:"fee_cents,omitempty"`
	BalanceCents      *int64   `json:"balance_cents,omitempty"`
	BankCategory      *string  `json:"bank_category,omitempty"`
	BankTxType        *string  `json:"bank_tx_type,omitempty"`
	ExternalRef       *string  `json:"external_ref,omitempty"`
	SourceFingerprint *string  `json:"source_fingerprint,omitempty"`
	DedupHash         *string  `json:"dedup_hash,omitempty"`
	DedupStrength     string   `json:"dedup_strength"`
	Decision          string   `json:"decision"`
	DecisionReason    *string  `json:"decision_reason,omitempty"`
	ParseWarnings     []string `json:"parse_warnings"`
	EditedFields      map[string]any `json:"edited_fields,omitempty"`
	EditedAt          *string  `json:"edited_at,omitempty"`
	ValidatedAt       *string  `json:"validated_at,omitempty"`
	TransactionUUID   *string  `json:"transaction_uuid,omitempty"`
	OriginalRowJSON   string   `json:"-"`
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type scanner interface {
	Scan(dest ...any) error
}

func insertPreviewTx(ctx context.Context, tx *sql.Tx, run ImportRun, rows []ImportRunRow) error {
	warningsJSON, err := json.Marshal(run.Warnings)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO import_runs (
		   uuid, product_uuid, file_name, file_ext, mime_type, file_sha256,
		   detected_format_key, detected_bank_code, detected_product_kind,
		   detector_status, confidence, status, total_rows, resolved_rows,
		   pending_rows, import_rows, duplicate_rows, rejected_rows, warning_count, warnings_json,
		   stored_file_path, file_purge_at, history_purge_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)` ,
		run.UUID, run.ProductUUID, run.FileName, nullString(run.FileExt), nullString(run.MimeType), run.FileSHA256,
		nullString(run.DetectedFormatKey), nullString(run.DetectedBankCode), nullString(run.DetectedProductKind),
		run.DetectorStatus, run.Confidence, run.Status, run.TotalRows, run.ResolvedRows,
		run.PendingRows, run.ImportRows,
		run.DuplicateRows, run.RejectedRows, run.WarningCount, string(warningsJSON), nullString(run.StoredFilePath),
		run.FilePurgeAt, run.HistoryPurgeAt,
	)
	if err != nil {
		return fmt.Errorf("insert import run: %w", err)
	}
	for _, row := range rows {
		rowWarningsJSON, err := json.Marshal(row.ParseWarnings)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO import_run_rows (
			   run_uuid, row_index, booked_at, value_date, direction, amount_cents,
			   currency, status, counterparty, counterparty_iban, description,
			   fee_cents, balance_cents, bank_category, bank_tx_type, external_ref,
			   source_fingerprint, dedup_hash, dedup_strength, decision, decision_reason,
			   parse_warnings_json, original_row_json, edited_fields_json, edited_at, validated_at, transaction_uuid
			 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)` ,
			run.UUID, row.RowIndex, ptrString(row.BookedAt), ptrString(row.ValueDate), ptrString(row.Direction), ptrInt64(row.AmountCents),
			ptrString(row.Currency), ptrString(row.Status), ptrString(row.Counterparty), ptrString(row.CounterpartyIBAN), ptrString(row.Description),
			ptrInt64(row.FeeCents), ptrInt64(row.BalanceCents), ptrString(row.BankCategory), ptrString(row.BankTxType), ptrString(row.ExternalRef),
			ptrString(row.SourceFingerprint), ptrString(row.DedupHash), row.DedupStrength, row.Decision, ptrString(row.DecisionReason), string(rowWarningsJSON), row.OriginalRowJSON, jsonObject(row.EditedFields), ptrString(row.EditedAt), ptrString(row.ValidatedAt), ptrString(row.TransactionUUID),
		)
		if err != nil {
			return fmt.Errorf("insert import row %d: %w", row.RowIndex, err)
		}
	}
	return nil
}

func loadRun(ctx context.Context, q queryer, runUUID string) (ImportRun, error) {
	row := q.QueryRowContext(ctx,
		`SELECT uuid, product_uuid, file_name, file_ext, mime_type, file_sha256,
		        detected_format_key, detected_bank_code, detected_product_kind,
		        detector_status, confidence, status, total_rows, resolved_rows,
		        pending_rows, import_rows,
		        duplicate_rows, rejected_rows, warning_count, warnings_json,
		        stored_file_path, file_purge_at, file_purged_at, history_purge_at,
		        uploaded_at, committed_at, updated_at
		 FROM import_runs WHERE uuid = ?`, runUUID)
	return scanRun(row)
}

func listHistoryRuns(ctx context.Context, db *sql.DB, productUUID string, limit int) ([]ImportRun, error) {
	q := `SELECT uuid, product_uuid, file_name, file_ext, mime_type, file_sha256,
	             detected_format_key, detected_bank_code, detected_product_kind,
	             detector_status, confidence, status, total_rows, resolved_rows,
	             pending_rows, import_rows,
	             duplicate_rows, rejected_rows, warning_count, warnings_json,
	             stored_file_path, file_purge_at, file_purged_at, history_purge_at,
	             uploaded_at, committed_at, updated_at
	      FROM import_runs WHERE history_purge_at > strftime('%Y-%m-%dT%H:%M:%SZ','now')`
	args := []any{}
	if strings.TrimSpace(productUUID) != "" {
		q += ` AND product_uuid = ?`
		args = append(args, productUUID)
	}
	q += ` ORDER BY uploaded_at DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ImportRun{}
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func loadRunRows(ctx context.Context, q queryer, runUUID string, page, pageSize int) ([]ImportRunRow, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 100
	}
	offset := (page - 1) * pageSize
	rows, err := q.QueryContext(ctx,
		`SELECT row_index, booked_at, value_date, direction, amount_cents, currency,
		        status, counterparty, counterparty_iban, description, fee_cents,
		        balance_cents, bank_category, bank_tx_type, external_ref,
		        source_fingerprint, dedup_hash, dedup_strength, decision,
		        decision_reason, parse_warnings_json, original_row_json, edited_fields_json,
		        edited_at, validated_at, transaction_uuid
		 FROM import_run_rows WHERE run_uuid = ? ORDER BY row_index LIMIT ? OFFSET ?`,
		runUUID, pageSize, offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ImportRunRow{}
	for rows.Next() {
		row, err := scanRunRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func loadAllRunRowsTx(ctx context.Context, tx *sql.Tx, runUUID string) ([]ImportRunRow, error) {
	return loadRunRows(ctx, tx, runUUID, 1, 100000)
}

func loadRunRowTx(ctx context.Context, tx *sql.Tx, runUUID string, rowIndex int) (ImportRunRow, error) {
	row := tx.QueryRowContext(ctx,
		`SELECT row_index, booked_at, value_date, direction, amount_cents, currency,
		        status, counterparty, counterparty_iban, description, fee_cents,
		        balance_cents, bank_category, bank_tx_type, external_ref,
		        source_fingerprint, dedup_hash, dedup_strength, decision,
		        decision_reason, parse_warnings_json, original_row_json, edited_fields_json,
		        edited_at, validated_at, transaction_uuid
		 FROM import_run_rows WHERE run_uuid = ? AND row_index = ?`,
		runUUID, rowIndex,
	)
	return scanRunRow(row)
}

func findCommittedFile(ctx context.Context, q queryer, productUUID, sha string) (bool, error) {
	var count int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM import_runs WHERE product_uuid = ? AND file_sha256 = ? AND status IN ('committed', 'partial')`,
		productUUID, sha,
	).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func loadExistingDedupHashes(ctx context.Context, q queryer, productUUID string) (map[string]struct{}, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT dedup_hash FROM transactions WHERE product_uuid = ? AND dedup_hash IS NOT NULL AND deleted = 0`,
		productUUID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hashes := make(map[string]struct{})
	for rows.Next() {
		var dedup string
		if err := rows.Scan(&dedup); err != nil {
			return nil, err
		}
		hashes[dedup] = struct{}{}
	}
	return hashes, rows.Err()
}

func updateRowDecisionTx(ctx context.Context, tx *sql.Tx, runUUID string, rowIndex int, decision string, reason, transactionUUID *string) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE import_run_rows
		 SET decision = ?, decision_reason = ?, transaction_uuid = ?
		 WHERE run_uuid = ? AND row_index = ?`,
		decision, ptrString(reason), ptrString(transactionUUID), runUUID, rowIndex,
	)
	return err
}

func updateRowTx(ctx context.Context, tx *sql.Tx, runUUID string, row ImportRunRow) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE import_run_rows
		 SET booked_at = ?, value_date = ?, direction = ?, amount_cents = ?, currency = ?, status = ?,
		     counterparty = ?, counterparty_iban = ?, description = ?, fee_cents = ?, balance_cents = ?,
		     bank_category = ?, bank_tx_type = ?, external_ref = ?, source_fingerprint = ?, dedup_hash = ?,
		     dedup_strength = ?, decision = ?, decision_reason = ?, parse_warnings_json = ?,
		     edited_fields_json = ?, edited_at = ?, validated_at = ?, transaction_uuid = ?
		 WHERE run_uuid = ? AND row_index = ?`,
		ptrString(row.BookedAt), ptrString(row.ValueDate), ptrString(row.Direction), ptrInt64(row.AmountCents), ptrString(row.Currency), ptrString(row.Status),
		ptrString(row.Counterparty), ptrString(row.CounterpartyIBAN), ptrString(row.Description), ptrInt64(row.FeeCents), ptrInt64(row.BalanceCents),
		ptrString(row.BankCategory), ptrString(row.BankTxType), ptrString(row.ExternalRef), ptrString(row.SourceFingerprint), ptrString(row.DedupHash),
		row.DedupStrength, row.Decision, ptrString(row.DecisionReason), jsonArray(row.ParseWarnings), jsonObject(row.EditedFields), ptrString(row.EditedAt), ptrString(row.ValidatedAt), ptrString(row.TransactionUUID),
		runUUID, row.RowIndex,
	)
	return err
}


func updateRunCommittedTx(ctx context.Context, tx *sql.Tx, runUUID string, status string, committedAt *string) error {
	committedValue := any(nil)
	updatedAt := time.Now().UTC().Format(time.RFC3339)
	if committedAt != nil {
		committedValue = *committedAt
		updatedAt = *committedAt
	}
	_, err := tx.ExecContext(ctx,
		`UPDATE import_runs
		 SET status = ?, committed_at = COALESCE(committed_at, ?), updated_at = ?
		 WHERE uuid = ?`,
		status, committedValue, updatedAt, runUUID,
	)
	return err
}

func refreshRunCountsTx(ctx context.Context, tx *sql.Tx, runUUID string) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE import_runs
		 SET import_rows = (
		       SELECT COUNT(1) FROM import_run_rows WHERE run_uuid = import_runs.uuid AND decision = 'import' AND transaction_uuid IS NULL
		     ),
		     duplicate_rows = (
		       SELECT COUNT(1) FROM import_run_rows WHERE run_uuid = import_runs.uuid AND decision = 'duplicate'
		     ),
		     rejected_rows = (
		       SELECT COUNT(1) FROM import_run_rows WHERE run_uuid = import_runs.uuid AND decision = 'reject'
		     ),
		     pending_rows = (
		       SELECT COUNT(1) FROM import_run_rows WHERE run_uuid = import_runs.uuid AND decision = 'reject'
		     ),
		     resolved_rows = total_rows - (
		       SELECT COUNT(1) FROM import_run_rows WHERE run_uuid = import_runs.uuid AND decision = 'reject'
		     ),
		     updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')
		 WHERE uuid = ?`,
		runUUID,
	)
	return err
}

func discardRunTx(ctx context.Context, tx *sql.Tx, runUUID string, discardedAt string) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE import_runs SET status = 'discarded', file_purged_at = COALESCE(file_purged_at, ?), updated_at = ? WHERE uuid = ?`,
		discardedAt, discardedAt, runUUID,
	)
	return err
}

func scanRun(s scanner) (ImportRun, error) {
	var run ImportRun
	var fileExt, mimeType, detectedFormat, detectedBank, detectedKind, warningsJSON, storedFilePath sql.NullString
	var filePurgedAt, committedAt sql.NullString
	err := s.Scan(
		&run.UUID, &run.ProductUUID, &run.FileName, &fileExt, &mimeType, &run.FileSHA256,
		&detectedFormat, &detectedBank, &detectedKind,
		&run.DetectorStatus, &run.Confidence, &run.Status, &run.TotalRows, &run.ResolvedRows,
		&run.PendingRows, &run.ImportRows,
		&run.DuplicateRows, &run.RejectedRows, &run.WarningCount, &warningsJSON,
		&storedFilePath, &run.FilePurgeAt, &filePurgedAt, &run.HistoryPurgeAt,
		&run.UploadedAt, &committedAt, &run.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportRun{}, ErrNotFound
	}
	if err != nil {
		return ImportRun{}, err
	}
	run.FileExt = fileExt.String
	run.MimeType = mimeType.String
	run.DetectedFormatKey = detectedFormat.String
	run.DetectedBankCode = detectedBank.String
	run.DetectedProductKind = detectedKind.String
	run.StoredFilePath = storedFilePath.String
	if filePurgedAt.Valid {
		run.FilePurgedAt = &filePurgedAt.String
	}
	if committedAt.Valid {
		run.CommittedAt = &committedAt.String
	}
	if warningsJSON.Valid && warningsJSON.String != "" {
		if err := json.Unmarshal([]byte(warningsJSON.String), &run.Warnings); err != nil {
			return ImportRun{}, err
		}
	}
	return run, nil
}

func scanRunRow(s scanner) (ImportRunRow, error) {
	var row ImportRunRow
	var bookedAt, valueDate, direction, amountCents, currency, status sql.NullString
	var counterparty, counterpartyIBAN, description sql.NullString
	var feeCents, balanceCents sql.NullInt64
	var bankCategory, bankTxType, externalRef, sourceFingerprint, dedupHash, decisionReason, transactionUUID sql.NullString
	var warningsJSON, originalJSON, editedFieldsJSON string
	var editedAt, validatedAt sql.NullString
	err := s.Scan(
		&row.RowIndex, &bookedAt, &valueDate, &direction, &amountCents, &currency,
		&status, &counterparty, &counterpartyIBAN, &description, &feeCents,
		&balanceCents, &bankCategory, &bankTxType, &externalRef,
		&sourceFingerprint, &dedupHash, &row.DedupStrength, &row.Decision,
		&decisionReason, &warningsJSON, &originalJSON, &editedFieldsJSON, &editedAt, &validatedAt, &transactionUUID,
	)
	if err != nil {
		return ImportRunRow{}, err
	}
	row.BookedAt = nullStringPtr(bookedAt)
	row.ValueDate = nullStringPtr(valueDate)
	row.Direction = nullStringPtr(direction)
	if amountCents.Valid {
		value, err := strconv.ParseInt(amountCents.String, 10, 64)
		if err == nil {
			row.AmountCents = &value
		}
	}
	row.Currency = nullStringPtr(currency)
	row.Status = nullStringPtr(status)
	row.Counterparty = nullStringPtr(counterparty)
	row.CounterpartyIBAN = nullStringPtr(counterpartyIBAN)
	row.Description = nullStringPtr(description)
	if feeCents.Valid {
		row.FeeCents = &feeCents.Int64
	}
	if balanceCents.Valid {
		row.BalanceCents = &balanceCents.Int64
	}
	row.BankCategory = nullStringPtr(bankCategory)
	row.BankTxType = nullStringPtr(bankTxType)
	row.ExternalRef = nullStringPtr(externalRef)
	row.SourceFingerprint = nullStringPtr(sourceFingerprint)
	row.DedupHash = nullStringPtr(dedupHash)
	row.DecisionReason = nullStringPtr(decisionReason)
	row.OriginalRowJSON = originalJSON
	if editedFieldsJSON != "" && editedFieldsJSON != "{}" {
		if err := json.Unmarshal([]byte(editedFieldsJSON), &row.EditedFields); err != nil {
			return ImportRunRow{}, err
		}
	}
	row.EditedAt = nullStringPtr(editedAt)
	row.ValidatedAt = nullStringPtr(validatedAt)
	row.TransactionUUID = nullStringPtr(transactionUUID)
	if warningsJSON != "" {
		if err := json.Unmarshal([]byte(warningsJSON), &row.ParseWarnings); err != nil {
			return ImportRunRow{}, err
		}
	}
	return row, nil
}

func nullString(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func jsonArray(values []string) string {
	raw, _ := json.Marshal(values)
	if len(raw) == 0 {
		return "[]"
	}
	return string(raw)
}

func jsonObject(values map[string]any) string {
	if len(values) == 0 {
		return "{}"
	}
	raw, _ := json.Marshal(values)
	if len(raw) == 0 {
		return "{}"
	}
	return string(raw)
}


func ptrString(value *string) any {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	return strings.TrimSpace(*value)
}

func ptrInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullStringPtr(value sql.NullString) *string {
	if !value.Valid || strings.TrimSpace(value.String) == "" {
		return nil
	}
	copy := strings.TrimSpace(value.String)
	return &copy
}