package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/config"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
	"github.com/lubosbabjak/fms/backend/internal/testutil"
)

// apiNoteApplier is a tiny applier used to exercise the sync HTTP layer.
type apiNoteApplier struct{}

func (apiNoteApplier) Kind() string { return "note" }

func (apiNoteApplier) Apply(ctx context.Context, ac opsync.ApplyCtx, op opsync.Op) error {
	switch op.OpType {
	case opsync.OpCreate, opsync.OpUpdate:
		_, err := ac.Tx.ExecContext(ctx,
			`INSERT INTO notes (uuid, body) VALUES (?, ?)
			 ON CONFLICT(uuid) DO UPDATE SET body = excluded.body`,
			op.EntityUUID, string(op.Payload))
		return err
	case opsync.OpDelete:
		_, err := ac.Tx.ExecContext(ctx, `DELETE FROM notes WHERE uuid = ?`, op.EntityUUID)
		return err
	default:
		return opsync.Reject("unknown op_type")
	}
}

func newSyncTestServer(t *testing.T) *Server {
	t.Helper()
	store, tenants, svc := testutil.NewAuthStack(t)
	s := New(&config.Config{Env: config.EnvDevelopment}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Control = store
	s.Tenants = tenants
	s.Auth = svc
	s.Sync = opsync.NewRegistry()
	s.Sync.Register(apiNoteApplier{})
	s.SetReady()
	return s
}

// loginForSync registers + logs in a user, creates the test projection table in
// the now-open tenant DB, and returns the session cookie.
func loginForSync(t *testing.T, s *Server) *http.Cookie {
	t.Helper()
	creds := map[string]string{"email": "sync@example.com", "password": "password123"}
	if rr := doJSON(t, s, http.MethodPost, "/api/auth/register", creds, nil); rr.Code != http.StatusCreated {
		t.Fatalf("register: got %d (%s)", rr.Code, rr.Body.String())
	}
	rr := doJSON(t, s, http.MethodPost, "/api/auth/login", creds, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login: got %d (%s)", rr.Code, rr.Body.String())
	}
	var body struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	h, ok := s.Tenants.Lookup(body.User.ID)
	if !ok {
		t.Fatal("expected open tenant handle after login")
	}
	if _, err := h.DB.Exec(`CREATE TABLE notes (uuid TEXT PRIMARY KEY, body TEXT NOT NULL)`); err != nil {
		t.Fatalf("create notes table: %v", err)
	}
	return sessionCookieFrom(t, rr)
}

func TestSyncPushPullRoundTrip(t *testing.T) {
	s := newSyncTestServer(t)
	cookie := loginForSync(t, s)

	push := map[string]any{
		"device_uuid": "dev-1",
		"ops": []map[string]any{
			{"op_id": "op-1", "hlc": "1000-0-dev", "entity_kind": "note", "entity_uuid": "n1", "op_type": "create", "payload": map[string]any{"body": "hello"}},
		},
	}
	rr := doJSON(t, s, http.MethodPost, "/api/sync/push", push, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("push: got %d (%s)", rr.Code, rr.Body.String())
	}
	var pushResp opsync.PushResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &pushResp); err != nil {
		t.Fatalf("decode push: %v", err)
	}
	if len(pushResp.Results) != 1 || pushResp.Results[0].Status != opsync.StatusAccepted || pushResp.Results[0].Seq != 1 {
		t.Fatalf("unexpected push results: %+v", pushResp.Results)
	}

	rr = doJSON(t, s, http.MethodGet, "/api/sync/pull?since=0&device_uuid=dev-1", nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("pull: got %d (%s)", rr.Code, rr.Body.String())
	}
	var pullResp opsync.PullResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &pullResp); err != nil {
		t.Fatalf("decode pull: %v", err)
	}
	if len(pullResp.Ops) != 1 || pullResp.Ops[0].EntityUUID != "n1" {
		t.Fatalf("unexpected pull ops: %+v", pullResp.Ops)
	}
	if pullResp.HeadSeq != 1 || pullResp.NextSince != 1 {
		t.Fatalf("pull cursors: head=%d next=%d", pullResp.HeadSeq, pullResp.NextSince)
	}
}

func TestSyncRequiresSession(t *testing.T) {
	s := newSyncTestServer(t)
	rr := doJSON(t, s, http.MethodGet, "/api/sync/pull?device_uuid=dev-1", nil, nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("pull without session: got %d want %d", rr.Code, http.StatusUnauthorized)
	}
	rr = doJSON(t, s, http.MethodPost, "/api/sync/push", map[string]any{"device_uuid": "d", "ops": []any{}}, nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("push without session: got %d want %d", rr.Code, http.StatusUnauthorized)
	}
}

func TestSyncPushValidatesOps(t *testing.T) {
	s := newSyncTestServer(t)
	cookie := loginForSync(t, s)

	bad := map[string]any{
		"device_uuid": "dev-1",
		"ops":         []map[string]any{{"op_id": "op-1", "hlc": "1000-0-dev", "entity_kind": "note", "entity_uuid": "n1", "op_type": "frobnicate"}},
	}
	rr := doJSON(t, s, http.MethodPost, "/api/sync/push", bad, cookie)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid op_type: got %d want %d", rr.Code, http.StatusBadRequest)
	}
}
