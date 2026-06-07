package tximport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lubosbabjak/fms/backend/internal/crypto"
	"github.com/lubosbabjak/fms/backend/internal/store"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
	"github.com/lubosbabjak/fms/backend/internal/tenant"
)

var importTxnNamespace = uuid.MustParse("82f4dfb8-1d95-46af-9dc8-96fa3d7ecb17")

// ValidationError is a user-facing import validation failure.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// PreviewInput is the preview request payload.
type PreviewInput struct {
	ProductUUID string
	FileName    string
	ContentType string
	File        io.Reader
}

// PreviewSummary is the preview counts summary.
type PreviewSummary struct {
	TotalRows     int `json:"total_rows"`
	ImportRows    int `json:"import_rows"`
	DuplicateRows int `json:"duplicate_rows"`
	RejectedRows  int `json:"rejected_rows"`
	WarningCount  int `json:"warning_count"`
}

// PreviewResult is the API-facing preview response.
type PreviewResult struct {
	Run       ImportRun      `json:"run"`
	Detector  DetectorResult `json:"detector"`
	Summary   PreviewSummary `json:"summary"`
	Rows      []ImportRunRow  `json:"rows"`
}

// RunPage contains a paginated import run view.
type RunPage struct {
	Run      ImportRun      `json:"run"`
	Rows     []ImportRunRow `json:"rows"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

// CommitResult is the final outcome of a commit attempt.
type CommitResult struct {
	Run ImportRun `json:"run"`
}

type EditRowInput struct {
	BookedAt     *string `json:"booked_at"`
	Direction    *string `json:"direction"`
	AmountCents  *int64  `json:"amount_cents"`
	Counterparty *string `json:"counterparty"`
	Description  *string `json:"description"`
	BankTxType   *string `json:"bank_tx_type"`
}

// Service orchestrates transaction import preview, commit and history.
type Service struct {
	DataDir          string
	MaxUploadBytes   int64
	FileRetention    time.Duration
	HistoryRetention time.Duration
	clock            *opsync.Clock
}

// NewService constructs a transaction import service.
func NewService(dataDir string, maxUploadBytes int64, fileRetention, historyRetention time.Duration) *Service {
	return &Service{
		DataDir:          dataDir,
		MaxUploadBytes:   maxUploadBytes,
		FileRetention:    fileRetention,
		HistoryRetention: historyRetention,
		clock:            opsync.NewClock("server-import"),
	}
}

// Preview parses, classifies and stages an uploaded file for later commit.
func (s *Service) Preview(ctx context.Context, h *tenant.Handle, in PreviewInput) (PreviewResult, error) {
	if h == nil {
		return PreviewResult{}, errors.New("missing tenant handle")
	}
	if err := s.CleanupExpired(ctx, h); err != nil {
		return PreviewResult{}, err
	}
	if strings.TrimSpace(in.ProductUUID) == "" {
		return PreviewResult{}, &ValidationError{Message: "product_uuid is required"}
	}
	if strings.TrimSpace(in.FileName) == "" {
		return PreviewResult{}, &ValidationError{Message: "file is required"}
	}
	raw, err := readAllLimited(in.File, s.MaxUploadBytes)
	if err != nil {
		return PreviewResult{}, &ValidationError{Message: err.Error()}
	}
	product, err := store.NewStore(h.DB).GetProduct(ctx, in.ProductUUID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return PreviewResult{}, &ValidationError{Message: "product not found"}
		}
		return PreviewResult{}, err
	}
	if product.Deleted {
		return PreviewResult{}, &ValidationError{Message: "product is deleted"}
	}
	runUUID := uuid.NewString()
	fileSHA := sha256Hex(raw)
	parser, detector := Detect(in.FileName, raw)
	parsed := ParsedFile{Detector: detector}
	if parser != nil {
		parsed, err = parser.Parse(ctx, readerFromBytes(raw))
		if err != nil {
			parsed = ParsedFile{
				Detector: DetectorResult{Status: "invalid", Confidence: "none", Reasons: []string{"parse-failed", err.Error()}},
			}
		}
	}
	detector = parsed.Detector
	if detector.Status == "" {
		detector = DetectorResult{Status: "unsupported", Confidence: "none", Reasons: []string{"no-supported-parser-matched"}}
	}
	exactDuplicate, err := findCommittedFile(ctx, h.DB, product.UUID, fileSHA)
	if err != nil {
		return PreviewResult{}, err
	}
	if detector.BankCode != "" && detector.BankCode != product.BankCode {
		detector.Confidence = "low"
		parsed.Warnings = append(parsed.Warnings, "detected bank does not match the selected product")
	}
	if detector.ProductKind != "" && detector.ProductKind != product.Kind {
		detector.Confidence = "low"
		parsed.Warnings = append(parsed.Warnings, "detected statement type does not match the selected product")
	}
	existingHashes, err := loadExistingDedupHashes(ctx, h.DB, product.UUID)
	if err != nil {
		return PreviewResult{}, err
	}
	rows := make([]ImportRunRow, 0, len(parsed.Rows))
	importRows := 0
	duplicateRows := 0
	rejectedRows := 0
	for _, normalized := range parsed.Rows {
		if normalized.SourceFingerprint == "" {
			normalized.SourceFingerprint = computeFingerprint(detector.FormatKey, normalized)
		}
		if normalized.DedupHash == "" {
			normalized.DedupHash, normalized.DedupStrength = computeStrongDedup(product.UUID, normalized)
		}
		decision, reason := classifyRow(normalized, product.Currency, exactDuplicate, existingHashes)
		if decision == "import" {
			importRows++
		} else if decision == "duplicate" {
			duplicateRows++
		} else {
			rejectedRows++
		}
		rows = append(rows, normalizedToRunRow(normalized, decision, reason))
	}
	if exactDuplicate {
		parsed.Warnings = append(parsed.Warnings, "this exact file was already imported for the selected product")
	}
	if duplicateRows > 0 {
		parsed.Warnings = append(parsed.Warnings, "some rows were classified as duplicates")
	}
	if rejectedRows > 0 {
		parsed.Warnings = append(parsed.Warnings, "some rows were rejected during validation")
	}
	filePath, err := s.storeRawFile(h.UserID, h.DEK, runUUID, raw)
	if err != nil {
		return PreviewResult{}, err
	}
	now := time.Now().UTC()
	run := ImportRun{
		UUID:                runUUID,
		ProductUUID:         product.UUID,
		FileName:            in.FileName,
		FileExt:             strings.ToLower(filepath.Ext(in.FileName)),
		MimeType:            in.ContentType,
		FileSHA256:          fileSHA,
		DetectedFormatKey:   detector.FormatKey,
		DetectedBankCode:    detector.BankCode,
		DetectedProductKind: detector.ProductKind,
		DetectorStatus:      detector.Status,
		Confidence:          nonEmpty(detector.Confidence, "none"),
		Status:              "preview",
		TotalRows:           len(rows),
		ResolvedRows:        len(rows) - rejectedRows,
		PendingRows:         rejectedRows,
		ImportRows:          importRows,
		DuplicateRows:       duplicateRows,
		RejectedRows:        rejectedRows,
		WarningCount:        len(uniqueStrings(parsed.Warnings)),
		Warnings:            uniqueStrings(parsed.Warnings),
		StoredFilePath:      filePath,
		FilePurgeAt:         now.Add(s.FileRetention).Format(time.RFC3339),
		HistoryPurgeAt:      now.Add(s.HistoryRetention).Format(time.RFC3339),
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return PreviewResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertPreviewTx(ctx, tx, run, rows); err != nil {
		_ = s.deleteStoredFile(filePath)
		return PreviewResult{}, err
	}
	if err := tx.Commit(); err != nil {
		_ = s.deleteStoredFile(filePath)
		return PreviewResult{}, err
	}
	stored, err := loadRun(ctx, h.DB, run.UUID)
	if err != nil {
		return PreviewResult{}, err
	}
	return PreviewResult{
		Run:       stored,
		Detector:  detector,
		Summary:   PreviewSummary{TotalRows: stored.TotalRows, ImportRows: stored.ImportRows, DuplicateRows: stored.DuplicateRows, RejectedRows: stored.RejectedRows, WarningCount: stored.WarningCount},
		Rows:      rows,
	}, nil
}

// GetRun returns one staged import run and a page of preview rows.
func (s *Service) GetRun(ctx context.Context, h *tenant.Handle, runUUID string, page, pageSize int) (RunPage, error) {
	if err := s.CleanupExpired(ctx, h); err != nil {
		return RunPage{}, err
	}
	run, err := loadRun(ctx, h.DB, runUUID)
	if err != nil {
		return RunPage{}, err
	}
	rows, err := loadRunRows(ctx, h.DB, runUUID, page, pageSize)
	if err != nil {
		return RunPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 100
	}
	return RunPage{Run: run, Rows: rows, Page: page, PageSize: pageSize}, nil
}

// EditRow updates one staged row, reclassifies it and refreshes run counts.
func (s *Service) EditRow(ctx context.Context, h *tenant.Handle, runUUID string, rowIndex int, in EditRowInput) (RunPage, error) {
	if err := s.CleanupExpired(ctx, h); err != nil {
		return RunPage{}, err
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return RunPage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	run, err := loadRun(ctx, tx, runUUID)
	if err != nil {
		return RunPage{}, err
	}
	if run.Status != "preview" && run.Status != "partial" {
		return RunPage{}, &ValidationError{Message: "only preview or partial runs can be edited"}
	}
	row, err := loadRunRowTx(ctx, tx, runUUID, rowIndex)
	if err != nil {
		return RunPage{}, err
	}
	if row.TransactionUUID != nil {
		return RunPage{}, &ValidationError{Message: "already imported rows cannot be edited"}
	}
	product, err := store.NewStore(h.DB).GetProduct(ctx, run.ProductUUID)
	if err != nil {
		return RunPage{}, err
	}
	original, err := parseOriginalRow(row)
	if err != nil {
		return RunPage{}, err
	}
	normalized, err := applyEdit(rowToNormalizedRow(row), run.DetectedFormatKey, run.ProductUUID, in)
	if err != nil {
		return RunPage{}, &ValidationError{Message: err.Error()}
	}
	refreshed := normalizedToRunRow(normalized, row.Decision, row.DecisionReason)
	refreshed.RowIndex = row.RowIndex
	refreshed.ParseWarnings = append([]string(nil), row.ParseWarnings...)
	refreshed.OriginalRowJSON = row.OriginalRowJSON
	refreshed.TransactionUUID = nil
	refreshed.EditedFields = diffEditedFields(original, normalized)
	now := time.Now().UTC().Format(time.RFC3339)
	if len(refreshed.EditedFields) > 0 {
		refreshed.EditedAt = &now
	} else {
		refreshed.EditedAt = nil
	}
	refreshed.ValidatedAt = &now
	existingHashes, err := loadExistingDedupHashes(ctx, tx, run.ProductUUID)
	if err != nil {
		return RunPage{}, err
	}
	decision, reason := classifyRow(normalized, product.Currency, false, existingHashes)
	refreshed.Decision = decision
	refreshed.DecisionReason = reason
	if err := updateRowTx(ctx, tx, runUUID, refreshed); err != nil {
		return RunPage{}, err
	}
	if err := refreshRunCountsTx(ctx, tx, runUUID); err != nil {
		return RunPage{}, err
	}
	if err := tx.Commit(); err != nil {
		return RunPage{}, err
	}
	return s.GetRun(ctx, h, runUUID, 1, 100000)
}

// ResetRow restores one staged row to the parser-produced values.
func (s *Service) ResetRow(ctx context.Context, h *tenant.Handle, runUUID string, rowIndex int) (RunPage, error) {
	if err := s.CleanupExpired(ctx, h); err != nil {
		return RunPage{}, err
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return RunPage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	run, err := loadRun(ctx, tx, runUUID)
	if err != nil {
		return RunPage{}, err
	}
	if run.Status != "preview" && run.Status != "partial" {
		return RunPage{}, &ValidationError{Message: "only preview or partial runs can be edited"}
	}
	row, err := loadRunRowTx(ctx, tx, runUUID, rowIndex)
	if err != nil {
		return RunPage{}, err
	}
	if row.TransactionUUID != nil {
		return RunPage{}, &ValidationError{Message: "already imported rows cannot be reset"}
	}
	original, err := parseOriginalRow(row)
	if err != nil {
		return RunPage{}, err
	}
	product, err := store.NewStore(h.DB).GetProduct(ctx, run.ProductUUID)
	if err != nil {
		return RunPage{}, err
	}
	existingHashes, err := loadExistingDedupHashes(ctx, tx, run.ProductUUID)
	if err != nil {
		return RunPage{}, err
	}
	decision, reason := classifyRow(original, product.Currency, false, existingHashes)
	refreshed := normalizedToRunRow(original, decision, reason)
	refreshed.OriginalRowJSON = row.OriginalRowJSON
	refreshed.ParseWarnings = append([]string(nil), original.ParseWarnings...)
	now := time.Now().UTC().Format(time.RFC3339)
	refreshed.ValidatedAt = &now
	if err := updateRowTx(ctx, tx, runUUID, refreshed); err != nil {
		return RunPage{}, err
	}
	if err := refreshRunCountsTx(ctx, tx, runUUID); err != nil {
		return RunPage{}, err
	}
	if err := tx.Commit(); err != nil {
		return RunPage{}, err
	}
	return s.GetRun(ctx, h, runUUID, 1, 100000)
}

// ListHistory returns prior non-purged transaction import runs.
func (s *Service) ListHistory(ctx context.Context, h *tenant.Handle, productUUID string, limit int) ([]ImportRun, error) {
	if err := s.CleanupExpired(ctx, h); err != nil {
		return nil, err
	}
	return listHistoryRuns(ctx, h.DB, productUUID, limit)
}

// Commit persists staged import rows into transactions and op_log.
func (s *Service) Commit(ctx context.Context, h *tenant.Handle, runUUID string) (CommitResult, error) {
	if err := s.CleanupExpired(ctx, h); err != nil {
		return CommitResult{}, err
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return CommitResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	run, err := loadRun(ctx, tx, runUUID)
	if err != nil {
		return CommitResult{}, err
	}
	if run.Status != "preview" && run.Status != "partial" {
		return CommitResult{}, &ValidationError{Message: "only preview or partial runs can be committed"}
	}
	if run.DetectorStatus != "matched" || run.Confidence != "high" {
		return CommitResult{}, &ValidationError{Message: "commit is blocked until detector confidence is high"}
	}
	rows, err := loadAllRunRowsTx(ctx, tx, runUUID)
	if err != nil {
		return CommitResult{}, err
	}
	existingHashes, err := loadExistingDedupHashes(ctx, tx, run.ProductUUID)
	if err != nil {
		return CommitResult{}, err
	}
	committedAt := time.Now().UTC().Format(time.RFC3339)
	importedRows := 0
	for _, row := range rows {
		if row.TransactionUUID != nil {
			continue
		}
		switch row.Decision {
		case "reject":
			continue
		case "duplicate":
			continue
		}
		if row.DedupHash != nil {
			if _, ok := existingHashes[*row.DedupHash]; ok {
				reason := "strong row identity already exists on this product"
				if err := updateRowDecisionTx(ctx, tx, runUUID, row.RowIndex, "duplicate", &reason, nil); err != nil {
					return CommitResult{}, err
				}
				continue
			}
		}
		transactionUUID := deterministicTransactionUUID(runUUID, row.RowIndex)
		payload, err := buildTransactionPayload(run.ProductUUID, row)
		if err != nil {
			return CommitResult{}, err
		}
		rawPayload, err := json.Marshal(payload)
		if err != nil {
			return CommitResult{}, err
		}
		op := opsync.Op{
			OpID:       fmt.Sprintf("import:%s:%d", runUUID, row.RowIndex),
			DeviceUUID: "server-import",
			HLC:        s.clock.Now().String(),
			EntityKind: "transaction",
			EntityUUID: transactionUUID,
			OpType:     opsync.OpCreate,
			Payload:    rawPayload,
		}
		if err := (store.TransactionApplier{}).Apply(ctx, opsync.ApplyCtx{Tx: tx, UserID: h.UserID}, op); err != nil {
			var rejection *opsync.RejectionError
			if errors.As(err, &rejection) {
				if err := updateRowDecisionTx(ctx, tx, runUUID, row.RowIndex, "reject", &rejection.Reason, nil); err != nil {
					return CommitResult{}, err
				}
				continue
			}
			return CommitResult{}, err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO op_log (op_id, device_uuid, hlc, entity_kind, entity_uuid, op_type, payload, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			op.OpID, op.DeviceUUID, op.HLC, op.EntityKind, op.EntityUUID, op.OpType, string(rawPayload), committedAt,
		); err != nil {
			return CommitResult{}, err
		}
		if err := updateRowDecisionTx(ctx, tx, runUUID, row.RowIndex, "import", nil, &transactionUUID); err != nil {
			return CommitResult{}, err
		}
		importedRows++
		if row.DedupHash != nil {
			existingHashes[*row.DedupHash] = struct{}{}
		}
	}
	if importedRows == 0 {
		return CommitResult{}, &ValidationError{Message: "at least one row must be importable before commit"}
	}
	if err := refreshRunCountsTx(ctx, tx, runUUID); err != nil {
		return CommitResult{}, err
	}
	refreshed, err := loadRun(ctx, tx, runUUID)
	if err != nil {
		return CommitResult{}, err
	}
	status := "committed"
	if refreshed.PendingRows > 0 {
		status = "partial"
	}
	if err := updateRunCommittedTx(ctx, tx, runUUID, status, &committedAt); err != nil {
		return CommitResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return CommitResult{}, err
	}
	stored, err := loadRun(ctx, h.DB, runUUID)
	if err != nil {
		return CommitResult{}, err
	}
	return CommitResult{Run: stored}, nil
}

// Discard abandons a preview run and purges its raw file immediately.
func (s *Service) Discard(ctx context.Context, h *tenant.Handle, runUUID string) error {
	if err := s.CleanupExpired(ctx, h); err != nil {
		return err
	}
	run, err := loadRun(ctx, h.DB, runUUID)
	if err != nil {
		return err
	}
	if run.StoredFilePath != "" {
		if err := s.deleteStoredFile(run.StoredFilePath); err != nil {
			return err
		}
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := discardRunTx(ctx, tx, runUUID, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// CleanupExpired removes expired raw files and history rows for one tenant DB.
func (s *Service) CleanupExpired(ctx context.Context, h *tenant.Handle) error {
	rows, err := h.DB.QueryContext(ctx,
		`SELECT uuid, stored_file_path FROM import_runs
		 WHERE stored_file_path IS NOT NULL AND stored_file_path != '' AND file_purged_at IS NULL
		   AND file_purge_at <= strftime('%Y-%m-%dT%H:%M:%SZ','now')`,
	)
	if err != nil {
		return err
	}
	defer rows.Close()
	type purgeFile struct{ runUUID, path string }
	var files []purgeFile
	for rows.Next() {
		var item purgeFile
		if err := rows.Scan(&item.runUUID, &item.path); err != nil {
			return err
		}
		files = append(files, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, file := range files {
		if err := s.deleteStoredFile(file.path); err != nil && !os.IsNotExist(err) {
			return err
		}
		if _, err := h.DB.ExecContext(ctx,
			`UPDATE import_runs SET file_purged_at = strftime('%Y-%m-%dT%H:%M:%SZ','now'), updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE uuid = ?`,
			file.runUUID,
		); err != nil {
			return err
		}
	}
	expiredRows, err := h.DB.QueryContext(ctx,
		`SELECT uuid, stored_file_path FROM import_runs WHERE history_purge_at <= strftime('%Y-%m-%dT%H:%M:%SZ','now')`,
	)
	if err != nil {
		return err
	}
	defer expiredRows.Close()
	var expired []purgeFile
	for expiredRows.Next() {
		var item purgeFile
		if err := expiredRows.Scan(&item.runUUID, &item.path); err != nil {
			return err
		}
		expired = append(expired, item)
	}
	if err := expiredRows.Err(); err != nil {
		return err
	}
	for _, item := range expired {
		if item.path != "" {
			if err := s.deleteStoredFile(item.path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if _, err := h.DB.ExecContext(ctx, `DELETE FROM import_runs WHERE uuid = ?`, item.runUUID); err != nil {
			return err
		}
	}
	return nil
}

func classifyRow(row NormalizedRow, productCurrency string, exactDuplicate bool, existingHashes map[string]struct{}) (string, *string) {
	if exactDuplicate {
		reason := "exact file already committed for this product"
		return "duplicate", &reason
	}
	if row.BookedAt == "" || row.Direction == "" || row.AmountCents <= 0 || strings.TrimSpace(row.Currency) == "" {
		reason := "mandatory fields are missing after normalization"
		return "reject", &reason
	}
	if row.Direction != "in" && row.Direction != "out" {
		reason := "direction must be in or out"
		return "reject", &reason
	}
	if row.Status != "posted" && row.Status != "pending" && row.Status != "reverted" {
		reason := "status must be posted, pending or reverted"
		return "reject", &reason
	}
	if strings.ToUpper(row.Currency) != strings.ToUpper(productCurrency) {
		reason := "row currency does not match the selected product"
		return "reject", &reason
	}
	if row.DedupHash != "" {
		if _, ok := existingHashes[row.DedupHash]; ok {
			reason := "strong row identity already exists on this product"
			return "duplicate", &reason
		}
	}
	return "import", nil
}

func normalizedToRunRow(row NormalizedRow, decision string, reason *string) ImportRunRow {
	bookedAt := row.BookedAt
	direction := row.Direction
	amount := row.AmountCents
	currency := row.Currency
	status := row.Status
	fee := row.FeeCents
	validatedAt := time.Now().UTC().Format(time.RFC3339)
	originalJSON, _ := json.Marshal(row)
	var sourceFingerprint *string
	if row.SourceFingerprint != "" {
		sourceFingerprint = &row.SourceFingerprint
	}
	var dedupHash *string
	if row.DedupHash != "" {
		dedupHash = &row.DedupHash
	}
	return ImportRunRow{
		RowIndex:          row.RowIndex,
		BookedAt:          &bookedAt,
		ValueDate:         row.ValueDate,
		Direction:         &direction,
		AmountCents:       &amount,
		Currency:          &currency,
		Status:            &status,
		Counterparty:      row.Counterparty,
		CounterpartyIBAN:  row.CounterpartyIBAN,
		Description:       row.Description,
		FeeCents:          &fee,
		BalanceCents:      row.BalanceCents,
		BankCategory:      row.BankCategory,
		BankTxType:        row.BankTxType,
		ExternalRef:       row.ExternalRef,
		SourceFingerprint: sourceFingerprint,
		DedupHash:         dedupHash,
		DedupStrength:     nonEmpty(row.DedupStrength, "none"),
		Decision:          decision,
		DecisionReason:    reason,
		ParseWarnings:     row.ParseWarnings,
		ValidatedAt:       &validatedAt,
		OriginalRowJSON:   string(originalJSON),
	}
}

func parseOriginalRow(row ImportRunRow) (NormalizedRow, error) {
	var out NormalizedRow
	if strings.TrimSpace(row.OriginalRowJSON) == "" {
		return out, errors.New("missing original row payload")
	}
	if err := json.Unmarshal([]byte(row.OriginalRowJSON), &out); err != nil {
		return out, err
	}
	return out, nil
}

func rowToNormalizedRow(row ImportRunRow) NormalizedRow {
	return NormalizedRow{
		RowIndex:          row.RowIndex,
		BookedAt:          stringPtrValue(row.BookedAt),
		ValueDate:         row.ValueDate,
		Direction:         stringPtrValue(row.Direction),
		AmountCents:       int64PtrValue(row.AmountCents),
		Currency:          stringPtrValue(row.Currency),
		Status:            stringPtrValue(row.Status),
		Counterparty:      row.Counterparty,
		CounterpartyIBAN:  row.CounterpartyIBAN,
		Description:       row.Description,
		FeeCents:          int64PtrValue(row.FeeCents),
		BalanceCents:      row.BalanceCents,
		BankCategory:      row.BankCategory,
		BankTxType:        row.BankTxType,
		ExternalRef:       row.ExternalRef,
		SourceFingerprint: stringPtrValue(row.SourceFingerprint),
		DedupHash:         stringPtrValue(row.DedupHash),
		DedupStrength:     row.DedupStrength,
		ParseWarnings:     append([]string(nil), row.ParseWarnings...),
	}
}

func applyEdit(row NormalizedRow, formatKey, productUUID string, in EditRowInput) (NormalizedRow, error) {
	if in.BookedAt != nil {
		bookedAt, err := parseISODateTimeUTC(*in.BookedAt)
		if err != nil || bookedAt == "" {
			return row, errors.New("booked_at must be a valid date")
		}
		row.BookedAt = bookedAt
	}
	if in.Direction != nil {
		direction := strings.ToLower(strings.TrimSpace(*in.Direction))
		if direction != "in" && direction != "out" {
			return row, errors.New("direction must be in or out")
		}
		row.Direction = direction
	}
	if in.AmountCents != nil {
		if *in.AmountCents <= 0 {
			return row, errors.New("amount_cents must be greater than 0")
		}
		row.AmountCents = *in.AmountCents
	}
	if in.Counterparty != nil {
		row.Counterparty = cleanOptionalString(*in.Counterparty)
	}
	if in.Description != nil {
		row.Description = cleanOptionalString(*in.Description)
	}
	if in.BankTxType != nil {
		row.BankTxType = cleanOptionalString(*in.BankTxType)
	}
	row.SourceFingerprint = computeFingerprint(formatKey, row)
	row.DedupHash, row.DedupStrength = computeStrongDedup(productUUID, row)
	return row, nil
}

func diffEditedFields(original, current NormalizedRow) map[string]any {
	fields := map[string]any{}
	if original.BookedAt != current.BookedAt {
		fields["booked_at"] = current.BookedAt
	}
	if original.Direction != current.Direction {
		fields["direction"] = current.Direction
	}
	if original.AmountCents != current.AmountCents {
		fields["amount_cents"] = current.AmountCents
	}
	if stringValue(original.Counterparty) != stringValue(current.Counterparty) {
		fields["counterparty"] = stringValue(current.Counterparty)
	}
	if stringValue(original.Description) != stringValue(current.Description) {
		fields["description"] = stringValue(current.Description)
	}
	if stringValue(original.BankTxType) != stringValue(current.BankTxType) {
		fields["bank_tx_type"] = stringValue(current.BankTxType)
	}
	return fields
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func stringPtrValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func int64PtrValue(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func cleanOptionalString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func buildTransactionPayload(productUUID string, row ImportRunRow) (map[string]any, error) {
	if row.BookedAt == nil || row.Direction == nil || row.AmountCents == nil || row.Currency == nil || row.Status == nil || row.FeeCents == nil {
		return nil, fmt.Errorf("staged row %d is missing transaction fields", row.RowIndex)
	}
	payload := map[string]any{
		"product_uuid": productUUID,
		"booked_at":    *row.BookedAt,
		"direction":    *row.Direction,
		"amount_cents": *row.AmountCents,
		"currency":     *row.Currency,
		"status":       *row.Status,
		"fee_cents":    *row.FeeCents,
		"source":       "import",
	}
	putOptional(payload, "value_date", row.ValueDate)
	putOptional(payload, "counterparty", row.Counterparty)
	putOptional(payload, "counterparty_iban", row.CounterpartyIBAN)
	putOptional(payload, "description", row.Description)
	putOptionalInt(payload, "balance_cents", row.BalanceCents)
	putOptional(payload, "bank_category", row.BankCategory)
	putOptional(payload, "bank_tx_type", row.BankTxType)
	putOptional(payload, "external_ref", row.ExternalRef)
	putOptional(payload, "dedup_hash", row.DedupHash)
	return payload, nil
}

func putOptional(dst map[string]any, key string, value *string) {
	if value != nil && strings.TrimSpace(*value) != "" {
		dst[key] = strings.TrimSpace(*value)
	}
}

func putOptionalInt(dst map[string]any, key string, value *int64) {
	if value != nil {
		dst[key] = *value
	}
}

func deterministicTransactionUUID(runUUID string, rowIndex int) string {
	return uuid.NewSHA1(importTxnNamespace, []byte(runUUID+":"+strconv.Itoa(rowIndex))).String()
}

func nonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (s *Service) storeRawFile(userID int64, dek []byte, runUUID string, raw []byte) (string, error) {
	importsDir := filepath.Join(s.DataDir, "tenants", strconv.FormatInt(userID, 10), "imports")
	workDir := filepath.Join(s.DataDir, "work")
	if err := os.MkdirAll(importsDir, 0o700); err != nil {
		return "", err
	}
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return "", err
	}
	plainPath := filepath.Join(workDir, fmt.Sprintf("%d.import.%s.bin", userID, runUUID))
	encPath := filepath.Join(importsDir, runUUID+".bin.enc")
	if err := os.WriteFile(plainPath, raw, 0o600); err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(plainPath) }()
	if err := crypto.EncryptFile(dek, plainPath, encPath); err != nil {
		return "", err
	}
	return encPath, nil
}

func (s *Service) deleteStoredFile(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	return os.Remove(path)
}