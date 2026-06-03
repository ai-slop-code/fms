package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/config"
	"github.com/lubosbabjak/fms/backend/internal/testutil"
)

func newAuthTestServer(t *testing.T) *Server {
	t.Helper()
	store, tenants, svc := testutil.NewAuthStack(t)
	s := New(&config.Config{Env: config.EnvDevelopment}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Control = store
	s.Tenants = tenants
	s.Auth = svc
	s.SetReady()
	return s
}

func doJSON(t *testing.T, s *Server, method, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rr := httptest.NewRecorder()
	s.Routes().ServeHTTP(rr, req)
	return rr
}

func sessionCookieFrom(t *testing.T, rr *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rr.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return c
		}
	}
	t.Fatalf("no %s cookie set", sessionCookie)
	return nil
}

func TestAuthRegisterLoginMeLogout(t *testing.T) {
	s := newAuthTestServer(t)
	creds := map[string]string{"email": "user@example.com", "password": "password123"}

	rr := doJSON(t, s, http.MethodPost, "/api/auth/register", creds, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register status: got %d want %d (%s)", rr.Code, http.StatusCreated, rr.Body.String())
	}

	rr = doJSON(t, s, http.MethodPost, "/api/auth/login", creds, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login status: got %d want %d (%s)", rr.Code, http.StatusOK, rr.Body.String())
	}
	cookie := sessionCookieFrom(t, rr)

	rr = doJSON(t, s, http.MethodGet, "/api/auth/me", nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("me status: got %d want %d", rr.Code, http.StatusOK)
	}
	var meBody struct {
		User struct {
			Email string `json:"email"`
			Role  string `json:"role"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &meBody); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if meBody.User.Email != "user@example.com" {
		t.Fatalf("me email: got %q want user@example.com", meBody.User.Email)
	}
	if meBody.User.Role != "operator" {
		t.Fatalf("first user role: got %q want operator", meBody.User.Role)
	}

	rr = doJSON(t, s, http.MethodPost, "/api/auth/logout", nil, cookie)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("logout status: got %d want %d", rr.Code, http.StatusNoContent)
	}

	rr = doJSON(t, s, http.MethodGet, "/api/auth/me", nil, cookie)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout: got %d want %d", rr.Code, http.StatusUnauthorized)
	}
}

func TestAuthBadPasswordRejected(t *testing.T) {
	s := newAuthTestServer(t)
	creds := map[string]string{"email": "user@example.com", "password": "password123"}
	if rr := doJSON(t, s, http.MethodPost, "/api/auth/register", creds, nil); rr.Code != http.StatusCreated {
		t.Fatalf("register: got %d", rr.Code)
	}

	bad := map[string]string{"email": "user@example.com", "password": "wrongpassword"}
	rr := doJSON(t, s, http.MethodPost, "/api/auth/login", bad, nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("login wrong password: got %d want %d", rr.Code, http.StatusUnauthorized)
	}
}

func TestAuthDuplicateEmailConflict(t *testing.T) {
	s := newAuthTestServer(t)
	creds := map[string]string{"email": "user@example.com", "password": "password123"}
	if rr := doJSON(t, s, http.MethodPost, "/api/auth/register", creds, nil); rr.Code != http.StatusCreated {
		t.Fatalf("first register: got %d", rr.Code)
	}
	rr := doJSON(t, s, http.MethodPost, "/api/auth/register", creds, nil)
	if rr.Code != http.StatusConflict {
		t.Fatalf("duplicate register: got %d want %d", rr.Code, http.StatusConflict)
	}
}

func TestAuthShortPasswordRejected(t *testing.T) {
	s := newAuthTestServer(t)
	creds := map[string]string{"email": "user@example.com", "password": "short"}
	rr := doJSON(t, s, http.MethodPost, "/api/auth/register", creds, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("short password register: got %d want %d", rr.Code, http.StatusBadRequest)
	}
}

func TestRequireSessionRejectsMissingCookie(t *testing.T) {
	s := newAuthTestServer(t)
	rr := doJSON(t, s, http.MethodGet, "/api/auth/me", nil, nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("me without cookie: got %d want %d", rr.Code, http.StatusUnauthorized)
	}

	rr = doJSON(t, s, http.MethodGet, "/api/auth/me", nil, &http.Cookie{Name: sessionCookie, Value: "bogus"})
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("me with bogus cookie: got %d want %d", rr.Code, http.StatusUnauthorized)
	}
}
