package tximport

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/migrate"
	tenantmigrate "github.com/lubosbabjak/fms/backend/internal/migrate/tenant"
	"github.com/lubosbabjak/fms/backend/internal/tenant"

	_ "modernc.org/sqlite"
)

var testDEK = []byte("0123456789abcdef0123456789abcdef")

func newImportHandle(t *testing.T) (*tenant.Handle, string) {
	t.Helper()
	dataDir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dataDir, "tenant.db"))
	if err != nil {
		t.Fatalf("open tenant db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`PRAGMA journal_mode=WAL;`); err != nil {
		t.Fatalf("enable wal: %v", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=ON;`); err != nil {
		t.Fatalf("enable foreign keys: %v", err)
	}
	if _, err := migrate.Apply(context.Background(), db, tenantmigrate.FS); err != nil {
		t.Fatalf("apply tenant migrations: %v", err)
	}
	return &tenant.Handle{UserID: 1, DB: db, DEK: append([]byte(nil), testDEK...)}, dataDir
}

func seedProduct(t *testing.T, h *tenant.Handle, uuid, kind, bankCode, currency string) {
	t.Helper()
	_, err := h.DB.Exec(
		`INSERT INTO products (uuid, kind, name, bank_code, currency, opening_balance_cents)
		 VALUES (?, ?, ?, ?, ?, 0)`,
		uuid, kind, kind+" product", bankCode, currency,
	)
	if err != nil {
		t.Fatalf("seed product: %v", err)
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "..", "specs", "trx_samples", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return raw
}

func TestPreviewSupportedFixtures(t *testing.T) {
	tests := []struct {
		name           string
		fixture        string
		productKind    string
		bankCode       string
		expectedFormat string
	}{
		{name: "revolut current", fixture: "revolut_current_account.csv", productKind: "current", bankCode: "revolut", expectedFormat: "revolut.current.csv.v1"},
		{name: "slsp current", fixture: "slsp_current_account.csv", productKind: "current", bankCode: "slsp", expectedFormat: "slsp.current.csv.v1"},
		{name: "slsp card", fixture: "slsp_credit_card.csv", productKind: "credit_card", bankCode: "slsp", expectedFormat: "slsp.credit_card.csv.v1"},
		{name: "vub xls", fixture: "vub_current_account.xls", productKind: "current", bankCode: "vub", expectedFormat: "vub.current.xls.v1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, dataDir := newImportHandle(t)
			seedProduct(t, h, "p1", tt.productKind, tt.bankCode, "EUR")
			svc := NewService(dataDir, 10*1024*1024, 168000000000000, 432000000000000)
			preview, err := svc.Preview(context.Background(), h, PreviewInput{
				ProductUUID: "p1",
				FileName:    tt.fixture,
				ContentType: "application/octet-stream",
				File:        readerFromBytes(readFixture(t, tt.fixture)),
			})
			if err != nil {
				t.Fatalf("preview: %v", err)
			}
			if preview.Detector.Status != "matched" {
				t.Fatalf("detector status: got %q want matched", preview.Detector.Status)
			}
			if preview.Detector.FormatKey != tt.expectedFormat {
				t.Fatalf("format key: got %q want %q", preview.Detector.FormatKey, tt.expectedFormat)
			}
			if preview.Summary.TotalRows == 0 {
				t.Fatalf("expected parsed rows, got 0")
			}
		})
	}
}

func TestPreviewAllowsZeroAmountImportRows(t *testing.T) {
	h, dataDir := newImportHandle(t)
	seedProduct(t, h, "p1", "current", "slsp", "EUR")
	svc := NewService(dataDir, 10*1024*1024, 168000000000000, 432000000000000)
	preview, err := svc.Preview(context.Background(), h, PreviewInput{
		ProductUUID: "p1",
		FileName:    "slsp_current_account.csv",
		ContentType: "text/csv",
		File:        readerFromBytes(readFixture(t, "slsp_current_account.csv")),
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	zeroRows := 0
	for _, row := range preview.Rows {
		if row.AmountCents != nil && *row.AmountCents == 0 {
			zeroRows++
			if row.Decision != "import" {
				t.Fatalf("zero amount row %d decision: got %q reason %v want import", row.RowIndex, row.Decision, row.DecisionReason)
			}
		}
	}
	if zeroRows == 0 {
		t.Fatalf("expected fixture to include zero amount rows")
	}
}

func TestCommitCreatesTransactionsAndOpLog(t *testing.T) {
	h, dataDir := newImportHandle(t)
	seedProduct(t, h, "p1", "current", "revolut", "EUR")
	svc := NewService(dataDir, 10*1024*1024, 168000000000000, 432000000000000)
	preview, err := svc.Preview(context.Background(), h, PreviewInput{
		ProductUUID: "p1",
		FileName:    "revolut_current_account.csv",
		ContentType: "text/csv",
		File:        readerFromBytes(readFixture(t, "revolut_current_account.csv")),
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	committed, err := svc.Commit(context.Background(), h, preview.Run.UUID)
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if committed.Run.Status != "committed" && committed.Run.Status != "partial" {
		t.Fatalf("run status: got %q want committed or partial", committed.Run.Status)
	}
	var txCount int
	if err := h.DB.QueryRow(`SELECT COUNT(1) FROM transactions WHERE product_uuid = ? AND source = 'import'`, "p1").Scan(&txCount); err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	if txCount == 0 {
		t.Fatalf("expected imported transactions, got 0")
	}
	var opCount int
	if err := h.DB.QueryRow(`SELECT COUNT(1) FROM op_log WHERE entity_kind = 'transaction' AND device_uuid = 'server-import'`).Scan(&opCount); err != nil {
		t.Fatalf("count op_log: %v", err)
	}
	if opCount != txCount {
		t.Fatalf("imported ops: got %d want %d", opCount, txCount)
	}
}

func TestCommitCreatesZeroAmountImportedTransactions(t *testing.T) {
	h, dataDir := newImportHandle(t)
	seedProduct(t, h, "p1", "current", "slsp", "EUR")
	svc := NewService(dataDir, 10*1024*1024, 168000000000000, 432000000000000)
	preview, err := svc.Preview(context.Background(), h, PreviewInput{
		ProductUUID: "p1",
		FileName:    "slsp_current_account.csv",
		ContentType: "text/csv",
		File:        readerFromBytes(readFixture(t, "slsp_current_account.csv")),
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if _, err := svc.Commit(context.Background(), h, preview.Run.UUID); err != nil {
		t.Fatalf("commit: %v", err)
	}
	var txCount int
	if err := h.DB.QueryRow(`SELECT COUNT(1) FROM transactions WHERE product_uuid = ? AND source = 'import' AND amount_cents = 0`, "p1").Scan(&txCount); err != nil {
		t.Fatalf("count zero amount imports: %v", err)
	}
	if txCount == 0 {
		t.Fatalf("expected zero amount imported transactions")
	}
}

func TestPreviewReuploadClassifiesDuplicates(t *testing.T) {
	h, dataDir := newImportHandle(t)
	seedProduct(t, h, "p1", "current", "revolut", "EUR")
	svc := NewService(dataDir, 10*1024*1024, 168000000000000, 432000000000000)
	raw := readFixture(t, "revolut_current_account.csv")
	first, err := svc.Preview(context.Background(), h, PreviewInput{ProductUUID: "p1", FileName: "revolut_current_account.csv", ContentType: "text/csv", File: readerFromBytes(raw)})
	if err != nil {
		t.Fatalf("first preview: %v", err)
	}
	if _, err := svc.Commit(context.Background(), h, first.Run.UUID); err != nil {
		t.Fatalf("first commit: %v", err)
	}
	second, err := svc.Preview(context.Background(), h, PreviewInput{ProductUUID: "p1", FileName: "revolut_current_account.csv", ContentType: "text/csv", File: readerFromBytes(raw)})
	if err != nil {
		t.Fatalf("second preview: %v", err)
	}
	if second.Summary.DuplicateRows == 0 {
		t.Fatalf("expected duplicate rows after reupload")
	}
	if second.Summary.DuplicateRows+second.Summary.ImportRows+second.Summary.RejectedRows != second.Summary.TotalRows {
		t.Fatalf("summary counts do not add up: %+v", second.Summary)
	}
}

func TestMismatchBlocksCommit(t *testing.T) {
	h, dataDir := newImportHandle(t)
	seedProduct(t, h, "p1", "current", "slsp", "EUR")
	svc := NewService(dataDir, 10*1024*1024, 168000000000000, 432000000000000)
	preview, err := svc.Preview(context.Background(), h, PreviewInput{
		ProductUUID: "p1",
		FileName:    "slsp_credit_card.csv",
		ContentType: "text/csv",
		File:        readerFromBytes(readFixture(t, "slsp_credit_card.csv")),
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Run.Confidence == "high" {
		t.Fatalf("expected preview confidence to be downgraded for product mismatch")
	}
	_, err = svc.Commit(context.Background(), h, preview.Run.UUID)
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("expected validation error, got %v", err)
	}
}

func TestCleanupExpiredPurgesFilesAndHistory(t *testing.T) {
	h, dataDir := newImportHandle(t)
	seedProduct(t, h, "p1", "current", "revolut", "EUR")
	svc := NewService(dataDir, 10*1024*1024, 168000000000000, 432000000000000)
	preview, err := svc.Preview(context.Background(), h, PreviewInput{
		ProductUUID: "p1",
		FileName:    "revolut_current_account.csv",
		ContentType: "text/csv",
		File:        readerFromBytes(readFixture(t, "revolut_current_account.csv")),
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	run, err := loadRun(context.Background(), h.DB, preview.Run.UUID)
	if err != nil {
		t.Fatalf("load run: %v", err)
	}
	if run.StoredFilePath == "" {
		t.Fatalf("expected stored file path")
	}
	if _, err := os.Stat(run.StoredFilePath); err != nil {
		t.Fatalf("stat stored file: %v", err)
	}
	if _, err := h.DB.Exec(
		`UPDATE import_runs SET file_purge_at = strftime('%Y-%m-%dT%H:%M:%SZ','now','-1 hour'), history_purge_at = strftime('%Y-%m-%dT%H:%M:%SZ','now','+1 hour') WHERE uuid = ?`,
		preview.Run.UUID,
	); err != nil {
		t.Fatalf("expire file retention: %v", err)
	}
	if err := svc.CleanupExpired(context.Background(), h); err != nil {
		t.Fatalf("cleanup file retention: %v", err)
	}
	run, err = loadRun(context.Background(), h.DB, preview.Run.UUID)
	if err != nil {
		t.Fatalf("reload run: %v", err)
	}
	if run.FilePurgedAt == nil {
		t.Fatalf("expected file_purged_at to be set")
	}
	if _, err := os.Stat(run.StoredFilePath); !os.IsNotExist(err) {
		t.Fatalf("expected stored file to be deleted, got %v", err)
	}
	if _, err := h.DB.Exec(
		`UPDATE import_runs SET history_purge_at = strftime('%Y-%m-%dT%H:%M:%SZ','now','-1 hour') WHERE uuid = ?`,
		preview.Run.UUID,
	); err != nil {
		t.Fatalf("expire history retention: %v", err)
	}
	if err := svc.CleanupExpired(context.Background(), h); err != nil {
		t.Fatalf("cleanup history retention: %v", err)
	}
	_, err = loadRun(context.Background(), h.DB, preview.Run.UUID)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected run to be purged, got %v", err)
	}
}
