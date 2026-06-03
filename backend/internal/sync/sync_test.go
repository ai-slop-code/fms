package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/migrate"
	tenantmigrate "github.com/lubosbabjak/fms/backend/internal/migrate/tenant"

	_ "modernc.org/sqlite"
)

// noteApplier is a minimal test applier projecting a `notes` table. It rejects
// the body "reject" (domain rejection) and refuses to resurrect tombstoned
// notes.
type noteApplier struct{}

func (noteApplier) Kind() string { return "note" }

func (noteApplier) Apply(ctx context.Context, ac ApplyCtx, op Op) error {
	switch op.OpType {
	case OpCreate, OpUpdate:
		var p struct {
			Body *string `json:"body"`
		}
		if len(op.Payload) > 0 {
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return Reject("invalid payload")
			}
		}
		if p.Body != nil && *p.Body == "reject" {
			return Reject("body not allowed")
		}
		var deleted int
		err := ac.Tx.QueryRowContext(ctx, `SELECT deleted FROM notes WHERE uuid = ?`, op.EntityUUID).Scan(&deleted)
		if err == nil && deleted == 1 {
			return nil // tombstoned: a late update cannot resurrect it
		}
		body := ""
		if p.Body != nil {
			body = *p.Body
		}
		_, err = ac.Tx.ExecContext(ctx,
			`INSERT INTO notes (uuid, body, deleted) VALUES (?, ?, 0)
			 ON CONFLICT(uuid) DO UPDATE SET body = excluded.body`,
			op.EntityUUID, body)
		return err
	case OpDelete:
		_, err := ac.Tx.ExecContext(ctx,
			`INSERT INTO notes (uuid, body, deleted) VALUES (?, '', 1)
			 ON CONFLICT(uuid) DO UPDATE SET deleted = 1`,
			op.EntityUUID)
		return err
	default:
		return Reject("unknown op_type")
	}
}

func newTenantTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "tenant.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`PRAGMA journal_mode=WAL;`); err != nil {
		t.Fatalf("wal: %v", err)
	}
	if _, err := migrate.Apply(context.Background(), db, tenantmigrate.FS); err != nil {
		t.Fatalf("apply tenant migrations: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE notes (uuid TEXT PRIMARY KEY, body TEXT NOT NULL, deleted INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatalf("create notes: %v", err)
	}
	return db
}

func newTestRegistry() *Registry {
	r := NewRegistry()
	r.Register(noteApplier{})
	return r
}

func noteOp(opID, hlc, uuid, opType, body string) Op {
	var payload json.RawMessage
	if body != "" {
		payload = json.RawMessage(fmt.Sprintf(`{"body":%q}`, body))
	}
	return Op{OpID: opID, HLC: hlc, EntityKind: "note", EntityUUID: uuid, OpType: opType, Payload: payload}
}

func TestRegistryGet(t *testing.T) {
	r := newTestRegistry()
	if _, ok := r.Get("note"); !ok {
		t.Fatal("expected note applier registered")
	}
	if _, ok := r.Get("missing"); ok {
		t.Fatal("did not expect missing applier")
	}
}

func TestPushAssignsIncreasingSeq(t *testing.T) {
	db := newTenantTestDB(t)
	reg := newTestRegistry()
	ctx := context.Background()

	resp, err := Push(ctx, db, reg, 1, "dev-1", []Op{
		noteOp("op-1", "1000-0-dev", "n1", OpCreate, "first"),
		noteOp("op-2", "1000-1-dev", "n2", OpCreate, "second"),
	})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if len(resp.Results) != 2 {
		t.Fatalf("results: got %d want 2", len(resp.Results))
	}
	if resp.Results[0].Status != StatusAccepted || resp.Results[1].Status != StatusAccepted {
		t.Fatalf("expected both accepted: %+v", resp.Results)
	}
	if resp.Results[0].Seq != 1 || resp.Results[1].Seq != 2 {
		t.Fatalf("seq: got %d,%d want 1,2", resp.Results[0].Seq, resp.Results[1].Seq)
	}
	if resp.HeadSeq != 2 {
		t.Fatalf("head_seq: got %d want 2", resp.HeadSeq)
	}
}

func TestPushOrdersByHLC(t *testing.T) {
	db := newTenantTestDB(t)
	reg := newTestRegistry()
	ctx := context.Background()

	// Submit out of HLC order; server must order by HLC before assigning seq.
	resp, err := Push(ctx, db, reg, 1, "dev-1", []Op{
		noteOp("op-late", "2000-0-dev", "n2", OpCreate, "late"),
		noteOp("op-early", "1000-0-dev", "n1", OpCreate, "early"),
	})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	bySeq := map[string]int64{}
	for _, r := range resp.Results {
		bySeq[r.OpID] = r.Seq
	}
	if bySeq["op-early"] >= bySeq["op-late"] {
		t.Fatalf("expected op-early before op-late: %+v", bySeq)
	}
}

func TestPushDuplicateReturnsSameSeqWithoutDoubleApply(t *testing.T) {
	db := newTenantTestDB(t)
	reg := newTestRegistry()
	ctx := context.Background()

	if _, err := Push(ctx, db, reg, 1, "dev-1", []Op{noteOp("op-1", "1000-0-dev", "n1", OpCreate, "v1")}); err != nil {
		t.Fatalf("first push: %v", err)
	}
	// Re-send the same op_id but with a different body; must not re-apply.
	resp, err := Push(ctx, db, reg, 1, "dev-1", []Op{noteOp("op-1", "1000-0-dev", "n1", OpUpdate, "v2")})
	if err != nil {
		t.Fatalf("second push: %v", err)
	}
	if resp.Results[0].Status != StatusDuplicate || resp.Results[0].Seq != 1 {
		t.Fatalf("expected duplicate seq 1: %+v", resp.Results[0])
	}
	var body string
	if err := db.QueryRow(`SELECT body FROM notes WHERE uuid = 'n1'`).Scan(&body); err != nil {
		t.Fatalf("scan body: %v", err)
	}
	if body != "v1" {
		t.Fatalf("duplicate must not re-apply: body got %q want v1", body)
	}
}

func TestPushRejectedLeavesNoOpLogAndRollsBack(t *testing.T) {
	db := newTenantTestDB(t)
	reg := newTestRegistry()
	ctx := context.Background()

	resp, err := Push(ctx, db, reg, 1, "dev-1", []Op{
		noteOp("op-ok", "1000-0-dev", "n1", OpCreate, "good"),
		noteOp("op-bad", "1000-1-dev", "n2", OpCreate, "reject"),
		noteOp("op-ok2", "1000-2-dev", "n3", OpCreate, "good2"),
	})
	if err != nil {
		t.Fatalf("push: %v", err)
	}

	status := map[string]PushResult{}
	for _, r := range resp.Results {
		status[r.OpID] = r
	}
	if status["op-bad"].Status != StatusRejected || status["op-bad"].Reason == "" {
		t.Fatalf("expected op-bad rejected with reason: %+v", status["op-bad"])
	}
	if status["op-ok"].Status != StatusAccepted || status["op-ok2"].Status != StatusAccepted {
		t.Fatalf("siblings should commit: %+v", status)
	}

	// Rejected op leaves no op_log row.
	var count int
	if err := db.QueryRow(`SELECT COUNT(1) FROM op_log WHERE op_id = 'op-bad'`).Scan(&count); err != nil {
		t.Fatalf("count op_log: %v", err)
	}
	if count != 0 {
		t.Fatalf("rejected op must not be logged: got %d rows", count)
	}
	// Its projection write is rolled back.
	if err := db.QueryRow(`SELECT COUNT(1) FROM notes WHERE uuid = 'n2'`).Scan(&count); err != nil {
		t.Fatalf("count notes: %v", err)
	}
	if count != 0 {
		t.Fatalf("rejected projection must roll back: got %d rows", count)
	}
	// Siblings committed.
	if err := db.QueryRow(`SELECT COUNT(1) FROM notes WHERE uuid IN ('n1','n3')`).Scan(&count); err != nil {
		t.Fatalf("count sibling notes: %v", err)
	}
	if count != 2 {
		t.Fatalf("siblings must commit: got %d want 2", count)
	}
}

func TestPushUnknownKindRejected(t *testing.T) {
	db := newTenantTestDB(t)
	reg := newTestRegistry()
	ctx := context.Background()

	resp, err := Push(ctx, db, reg, 1, "dev-1", []Op{
		{OpID: "op-x", HLC: "1000-0-dev", EntityKind: "ghost", EntityUUID: "g1", OpType: OpCreate, Payload: json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if resp.Results[0].Status != StatusRejected {
		t.Fatalf("unknown kind should be rejected: %+v", resp.Results[0])
	}
}

func TestPullReturnsOpsAfterSinceWithPaging(t *testing.T) {
	db := newTenantTestDB(t)
	reg := newTestRegistry()
	ctx := context.Background()

	ops := make([]Op, 0, 5)
	for i := 0; i < 5; i++ {
		ops = append(ops, noteOp(fmt.Sprintf("op-%d", i), fmt.Sprintf("1000-%d-dev", i), fmt.Sprintf("n%d", i), OpCreate, "x"))
	}
	if _, err := Push(ctx, db, reg, 1, "dev-1", ops); err != nil {
		t.Fatalf("push: %v", err)
	}

	// Page 1: limit 2 from since 0.
	page1, err := Pull(ctx, db, 1, "dev-1", 0, 2)
	if err != nil {
		t.Fatalf("pull page1: %v", err)
	}
	if len(page1.Ops) != 2 || page1.Ops[0].Seq != 1 || page1.Ops[1].Seq != 2 {
		t.Fatalf("page1 ops: %+v", page1.Ops)
	}
	if page1.NextSince != 2 {
		t.Fatalf("page1 next_since: got %d want 2", page1.NextSince)
	}
	if page1.HeadSeq != 5 {
		t.Fatalf("page1 head_seq: got %d want 5", page1.HeadSeq)
	}

	// Page 2: continue from next_since.
	page2, err := Pull(ctx, db, 1, "dev-1", page1.NextSince, 2)
	if err != nil {
		t.Fatalf("pull page2: %v", err)
	}
	if len(page2.Ops) != 2 || page2.Ops[0].Seq != 3 {
		t.Fatalf("page2 ops: %+v", page2.Ops)
	}

	// Cursor advanced to highest pulled seq.
	var lastSeq int64
	if err := db.QueryRow(`SELECT last_seq FROM sync_cursors WHERE device_uuid = 'dev-1'`).Scan(&lastSeq); err != nil {
		t.Fatalf("scan cursor: %v", err)
	}
	if lastSeq != 4 {
		t.Fatalf("cursor: got %d want 4", lastSeq)
	}
}

func TestTombstoneCannotBeResurrected(t *testing.T) {
	db := newTenantTestDB(t)
	reg := newTestRegistry()
	ctx := context.Background()

	if _, err := Push(ctx, db, reg, 1, "dev-1", []Op{
		noteOp("op-create", "1000-0-dev", "n1", OpCreate, "alive"),
		noteOp("op-delete", "1000-1-dev", "n1", OpDelete, ""),
		noteOp("op-late-update", "1000-2-dev", "n1", OpUpdate, "back"),
	}); err != nil {
		t.Fatalf("push: %v", err)
	}

	var deleted int
	var body string
	if err := db.QueryRow(`SELECT deleted, body FROM notes WHERE uuid = 'n1'`).Scan(&deleted, &body); err != nil {
		t.Fatalf("scan note: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("note must stay deleted: got deleted=%d body=%q", deleted, body)
	}
}
