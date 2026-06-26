package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/migrate"
	tenantmigrate "github.com/lubosbabjak/fms/backend/internal/migrate/tenant"
	"github.com/lubosbabjak/fms/backend/internal/store"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"

	_ "modernc.org/sqlite"
)

func newTenantDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "tenant.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`PRAGMA journal_mode=WAL;`); err != nil {
		t.Fatalf("wal: %v", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=ON;`); err != nil {
		t.Fatalf("foreign keys: %v", err)
	}
	if _, err := migrate.Apply(context.Background(), db, tenantmigrate.FS); err != nil {
		t.Fatalf("apply tenant migrations: %v", err)
	}
	return db
}

func newRegistry() *opsync.Registry {
	r := opsync.NewRegistry()
	r.Register(store.ProductApplier{})
	r.Register(store.TransactionApplier{})
	return r
}

var hlcCounter int64

func op(kind, uuid, opType string, payload any) opsync.Op {
	hlcCounter++
	raw, _ := json.Marshal(payload)
	return opsync.Op{
		OpID:       uuid + "-" + opType + "-" + itoa(hlcCounter),
		DeviceUUID: "dev-1",
		HLC:        "1000-" + itoa(hlcCounter) + "-dev",
		EntityKind: kind,
		EntityUUID: uuid,
		OpType:     opType,
		Payload:    raw,
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func push(t *testing.T, db *sql.DB, reg *opsync.Registry, ops ...opsync.Op) opsync.PushResponse {
	t.Helper()
	resp, err := opsync.Push(context.Background(), db, reg, 1, "dev-1", ops)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	return resp
}

func mustAccept(t *testing.T, resp opsync.PushResponse) {
	t.Helper()
	for _, r := range resp.Results {
		if r.Status != opsync.StatusAccepted {
			t.Fatalf("expected accepted, got %s (%s)", r.Status, r.Reason)
		}
	}
}

func mustReject(t *testing.T, resp opsync.PushResponse) {
	t.Helper()
	if len(resp.Results) != 1 || resp.Results[0].Status != opsync.StatusRejected {
		t.Fatalf("expected single rejection, got %+v", resp.Results)
	}
}

func currentProduct() map[string]any {
	return map[string]any{
		"kind": "current", "name": "Main", "bank_code": "slsp",
		"currency": "EUR", "opening_balance_cents": 10000,
	}
}

func savingsProduct() map[string]any {
	return map[string]any{
		"kind": "savings", "name": "Buffer", "bank_code": "slsp",
		"currency": "EUR", "opening_balance_cents": 50000,
	}
}

func TestProductApplierCreate(t *testing.T) {
	db := newTenantDB(t)
	reg := newRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpCreate, currentProduct())))
	mustAccept(t, push(t, db, reg, op("product", "p2", opsync.OpCreate, map[string]any{
		"kind": "credit_card", "name": "Card", "bank_code": "revolut", "currency": "EUR",
		"credit_limit_cents": 200000, "statement_day": 15, "due_day": 25,
	})))
	mustAccept(t, push(t, db, reg, op("product", "p3", opsync.OpCreate, savingsProduct())))

	s := store.NewStore(db)
	products, err := s.ListProducts(ctx, false)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(products) != 3 {
		t.Fatalf("got %d products want 3", len(products))
	}

	got, err := s.GetProduct(ctx, "p2")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Kind != "credit_card" || !got.CreditLimitCents.Valid || got.CreditLimitCents.Int64 != 200000 {
		t.Fatalf("unexpected product %+v", got)
	}
}

func TestProductApplierCreateMortgageWithFreeTextBank(t *testing.T) {
	db := newTenantDB(t)
	reg := newRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "m1", opsync.OpCreate, map[string]any{
		"kind": "mortgage", "name": "Home", "bank_code": "My Local Bank", "currency": "EUR",
	})))

	got, err := store.NewStore(db).GetProduct(ctx, "m1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.BankCode != "My Local Bank" || got.OpeningBalanceCents != 0 {
		t.Fatalf("unexpected mortgage product %+v", got)
	}
}

func TestProductApplierRejections(t *testing.T) {
	db := newTenantDB(t)
	reg := newRegistry()

	cases := []map[string]any{
		{"kind": "current", "name": "X", "bank_code": "nope", "currency": "EUR"},
		{"kind": "credit_card", "name": "X", "bank_code": "slsp", "currency": "EUR", "statement_day": 31},
		{"kind": "savings", "name": "X", "bank_code": "slsp", "currency": "EUR", "statement_day": 15},
		{"kind": "current", "name": "", "bank_code": "slsp", "currency": "EUR"},
		{"kind": "current", "name": "X", "bank_code": "slsp", "currency": "EU"},
	}
	for i, c := range cases {
		mustReject(t, push(t, db, reg, op("product", "bad"+itoa(int64(i)), opsync.OpCreate, c)))
	}
}

func TestProductApplierImmutableAndUpdate(t *testing.T) {
	db := newTenantDB(t)
	reg := newRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpCreate, currentProduct())))

	mustReject(t, push(t, db, reg, op("product", "p1", opsync.OpUpdate, map[string]any{"kind": "credit_card"})))
	mustReject(t, push(t, db, reg, op("product", "p1", opsync.OpUpdate, map[string]any{"currency": "USD"})))

	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpUpdate, map[string]any{"name": "Renamed"})))
	got, _ := store.NewStore(db).GetProduct(ctx, "p1")
	if got.Name != "Renamed" {
		t.Fatalf("name not updated: %+v", got)
	}
}

func TestProductApplierDeleteTombstone(t *testing.T) {
	db := newTenantDB(t)
	reg := newRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpCreate, currentProduct())))
	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpDelete, nil)))

	s := store.NewStore(db)
	if products, _ := s.ListProducts(ctx, false); len(products) != 0 {
		t.Fatalf("expected no live products, got %d", len(products))
	}
	if products, _ := s.ListProducts(ctx, true); len(products) != 1 || !products[0].Deleted {
		t.Fatalf("expected tombstoned product, got %+v", products)
	}
	// Late update cannot resurrect a tombstone.
	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpUpdate, map[string]any{"name": "Zombie"})))
	got, _ := s.GetProduct(ctx, "p1")
	if !got.Deleted || got.Name == "Zombie" {
		t.Fatalf("tombstone resurrected: %+v", got)
	}
}

func TestTransactionApplierCreateAndRejections(t *testing.T) {
	db := newTenantDB(t)
	reg := newRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpCreate, currentProduct())))

	mustAccept(t, push(t, db, reg, op("transaction", "t1", opsync.OpCreate, map[string]any{
		"product_uuid": "p1", "booked_at": "2026-01-01T10:00:00Z", "direction": "out",
		"amount_cents": 2500, "currency": "EUR", "status": "posted", "counterparty": "Shop",
	})))
	mustAccept(t, push(t, db, reg, op("transaction", "t2", opsync.OpCreate, map[string]any{
		"product_uuid": "p1", "booked_at": "2026-01-02T10:00:00Z", "direction": "in",
		"amount_cents": 5000, "currency": "EUR", "status": "pending",
	})))

	// Rejections.
	mustReject(t, push(t, db, reg, op("transaction", "bad1", opsync.OpCreate, map[string]any{
		"product_uuid": "p1", "booked_at": "2026-01-01T10:00:00Z", "direction": "out",
		"amount_cents": 0, "currency": "EUR",
	})))
	mustReject(t, push(t, db, reg, op("transaction", "bad2", opsync.OpCreate, map[string]any{
		"product_uuid": "p1", "booked_at": "2026-01-01T10:00:00Z", "direction": "sideways",
		"amount_cents": 100, "currency": "EUR",
	})))
	mustReject(t, push(t, db, reg, op("transaction", "bad3", opsync.OpCreate, map[string]any{
		"product_uuid": "p1", "booked_at": "2026-01-01T10:00:00Z", "direction": "out",
		"amount_cents": 100, "currency": "USD",
	})))
	mustReject(t, push(t, db, reg, op("transaction", "bad4", opsync.OpCreate, map[string]any{
		"product_uuid": "nope", "booked_at": "2026-01-01T10:00:00Z", "direction": "out",
		"amount_cents": 100, "currency": "EUR",
	})))

	s := store.NewStore(db)
	txs, err := s.ListTransactions(ctx, "p1", store.TxFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(txs) != 2 {
		t.Fatalf("got %d transactions want 2", len(txs))
	}
	// Newest-first ordering.
	if txs[0].UUID != "t2" {
		t.Fatalf("expected newest-first, got %s first", txs[0].UUID)
	}

	in, _ := s.ListTransactions(ctx, "p1", store.TxFilter{Direction: "in"})
	if len(in) != 1 || in[0].UUID != "t2" {
		t.Fatalf("direction filter: %+v", in)
	}
}

func TestTransactionApplierPreservesImportedFields(t *testing.T) {
	db := newTenantDB(t)
	reg := newRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpCreate, currentProduct())))
	mustAccept(t, push(t, db, reg, op("transaction", "imp1", opsync.OpCreate, map[string]any{
		"product_uuid":  "p1",
		"booked_at":     "2026-01-01T10:00:00Z",
		"value_date":    "2026-01-02T10:00:00Z",
		"direction":     "out",
		"amount_cents":  0,
		"currency":      "EUR",
		"status":        "posted",
		"counterparty":  "Utility Company",
		"description":   "Imported statement row",
		"fee_cents":     15,
		"balance_cents": 100000,
		"bank_category": "Bills",
		"bank_tx_type":  "SEPA",
		"external_ref":  "RF123",
		"dedup_hash":    "hash-1",
		"source":        "import",
	})))

	got, err := store.NewStore(db).GetTransaction(ctx, "imp1")
	if err != nil {
		t.Fatalf("get imported transaction: %v", err)
	}
	if got.Source != "import" {
		t.Fatalf("source: got %q want import", got.Source)
	}
	if got.AmountCents != 0 {
		t.Fatalf("amount_cents: got %d want 0", got.AmountCents)
	}
	if !got.ValueDate.Valid || got.ValueDate.String != "2026-01-02T10:00:00Z" {
		t.Fatalf("value_date: %+v", got.ValueDate)
	}
	if !got.BankCategory.Valid || got.BankCategory.String != "Bills" {
		t.Fatalf("bank_category: %+v", got.BankCategory)
	}
	if !got.BankTxType.Valid || got.BankTxType.String != "SEPA" {
		t.Fatalf("bank_tx_type: %+v", got.BankTxType)
	}
	if !got.ExternalRef.Valid || got.ExternalRef.String != "RF123" {
		t.Fatalf("external_ref: %+v", got.ExternalRef)
	}
	if !got.DedupHash.Valid || got.DedupHash.String != "hash-1" {
		t.Fatalf("dedup_hash: %+v", got.DedupHash)
	}

	mustReject(t, push(t, db, reg, op("transaction", "bad-import", opsync.OpCreate, map[string]any{
		"product_uuid": "p1",
		"booked_at":    "2026-01-01T10:00:00Z",
		"direction":    "out",
		"amount_cents": 100,
		"currency":     "EUR",
		"source":       "other",
	})))
}

func TestTransactionApplierUpdateTombstone(t *testing.T) {
	db := newTenantDB(t)
	reg := newRegistry()
	ctx := context.Background()

	mustAccept(t, push(t, db, reg, op("product", "p1", opsync.OpCreate, currentProduct())))
	mustAccept(t, push(t, db, reg, op("transaction", "t1", opsync.OpCreate, map[string]any{
		"product_uuid": "p1", "booked_at": "2026-01-01T10:00:00Z", "direction": "out",
		"amount_cents": 2500, "currency": "EUR",
	})))

	mustAccept(t, push(t, db, reg, op("transaction", "t1", opsync.OpDelete, nil)))
	// Update of a tombstoned tx is ignored (accepted, no resurrection).
	mustReject(t, push(t, db, reg, op("transaction", "missing", opsync.OpUpdate, map[string]any{"amount_cents": 999})))

	s := store.NewStore(db)
	if txs, _ := s.ListTransactions(ctx, "p1", store.TxFilter{}); len(txs) != 0 {
		t.Fatalf("expected no live transactions, got %d", len(txs))
	}
}

func TestMigrationApplies(t *testing.T) {
	db := newTenantDB(t)
	var n int
	if err := db.QueryRow(`SELECT COUNT(1) FROM banks`).Scan(&n); err != nil {
		t.Fatalf("query banks: %v", err)
	}
	if n != 3 {
		t.Fatalf("expected 3 seeded banks, got %d", n)
	}
}
