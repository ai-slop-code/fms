package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/config"
	"github.com/lubosbabjak/fms/backend/internal/store"
	"github.com/lubosbabjak/fms/backend/internal/testutil"
)

func TestReferenceBanks(t *testing.T) {
	store4test, tenants, svc := testutil.NewAuthStack(t)
	s := New(&config.Config{Env: config.EnvDevelopment}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Control = store4test
	s.Tenants = tenants
	s.Auth = svc
	s.SetReady()

	creds := map[string]string{"email": "banks@example.com", "password": "password123"}
	if rr := doJSON(t, s, http.MethodPost, "/api/auth/register", creds, nil); rr.Code != http.StatusCreated {
		t.Fatalf("register: got %d (%s)", rr.Code, rr.Body.String())
	}
	rr := doJSON(t, s, http.MethodPost, "/api/auth/login", creds, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login: got %d (%s)", rr.Code, rr.Body.String())
	}
	cookie := sessionCookieFrom(t, rr)

	rr = doJSON(t, s, http.MethodGet, "/api/reference/banks", nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("banks: got %d (%s)", rr.Code, rr.Body.String())
	}
	var resp struct {
		Banks []store.Bank `json:"banks"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Banks) != 3 {
		t.Fatalf("expected 3 banks, got %d", len(resp.Banks))
	}
}
