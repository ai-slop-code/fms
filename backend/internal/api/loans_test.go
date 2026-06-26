package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/lubosbabjak/fms/backend/internal/config"
	"github.com/lubosbabjak/fms/backend/internal/loan"
	"github.com/lubosbabjak/fms/backend/internal/store"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
	"github.com/lubosbabjak/fms/backend/internal/testutil"
)

func newLoanTestServer(t *testing.T) *Server {
	t.Helper()
	ctrl, tenants, svc := testutil.NewAuthStack(t)
	s := New(&config.Config{Env: config.EnvDevelopment}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Control = ctrl
	s.Tenants = tenants
	s.Auth = svc
	s.Sync = opsync.NewRegistry()
	s.Sync.Register(store.ProductApplier{})
	s.Sync.Register(store.TransactionApplier{})
	s.Sync.Register(store.LoanTermApplier{})
	s.Sync.Register(store.LoanRefixApplier{})
	s.SetReady()
	return s
}

func loginForLoans(t *testing.T, s *Server) *http.Cookie {
	t.Helper()
	creds := map[string]string{"email": "loans@example.com", "password": "password123"}
	if rr := doJSON(t, s, http.MethodPost, "/api/auth/register", creds, nil); rr.Code != http.StatusCreated {
		t.Fatalf("register: got %d (%s)", rr.Code, rr.Body.String())
	}
	rr := doJSON(t, s, http.MethodPost, "/api/auth/login", creds, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login: got %d (%s)", rr.Code, rr.Body.String())
	}
	return sessionCookieFrom(t, rr)
}

func pushOps(t *testing.T, s *Server, cookie *http.Cookie, ops ...map[string]any) {
	t.Helper()
	for i, o := range ops {
		o["hlc"] = "1000-" + itoa(int64(i)) + "-dev"
	}
	body := map[string]any{"device_uuid": "dev-1", "ops": ops}
	rr := doJSON(t, s, http.MethodPost, "/api/sync/push", body, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("push: got %d (%s)", rr.Code, rr.Body.String())
	}
	var resp opsync.PushResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode push: %v", err)
	}
	for _, r := range resp.Results {
		if r.Status != opsync.StatusAccepted {
			t.Fatalf("op %s rejected: %s", r.OpID, r.Reason)
		}
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func opMap(id, kind, uuid, opType string, payload map[string]any) map[string]any {
	return map[string]any{
		"op_id": id, "entity_kind": kind,
		"entity_uuid": uuid, "op_type": opType, "payload": payload,
	}
}

func TestGetLoanSchedule(t *testing.T) {
	s := newLoanTestServer(t)
	cookie := loginForLoans(t, s)

	pushOps(t, s, cookie,
		opMap("o1", "product", "m1", "create", map[string]any{
			"kind": "mortgage", "name": "Home", "bank_code": "slsp", "currency": "EUR",
		}),
		opMap("o2", "loan_term", "t1", "create", map[string]any{
			"product_uuid": "m1", "principal_cents": 12000000, "annual_rate_bps": 300,
			"term_months": 240, "start_date": "2026-01-01", "amortization": "annuity", "payment_day": 15,
		}),
		opMap("o3", "loan_refix", "r1", "create", map[string]any{
			"product_uuid": "m1", "from_date": "2026-01-01", "to_date": "2031-01-01", "annual_rate_bps": 300,
		}),
		opMap("o4", "loan_refix", "r2", "create", map[string]any{
			"product_uuid": "m1", "from_date": "2031-01-01", "to_date": "2046-01-01", "annual_rate_bps": 600,
		}),
	)

	rr := doJSON(t, s, http.MethodGet, "/api/loans/m1/schedule", nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("schedule: got %d (%s)", rr.Code, rr.Body.String())
	}
	var resp struct {
		Summary       loan.Summary         `json:"summary"`
		Rows          []loan.ScheduleRow   `json:"rows"`
		RefixOverview []loan.RefixOverview `json:"refix_overview"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode schedule: %v", err)
	}
	if len(resp.Rows) != 240 {
		t.Fatalf("expected 240 rows, got %d", len(resp.Rows))
	}
	if resp.Rows[len(resp.Rows)-1].BalanceCents != 0 {
		t.Fatalf("final balance = %d, want 0", resp.Rows[len(resp.Rows)-1].BalanceCents)
	}
	if resp.Summary.MonthlyPaymentCents <= 0 {
		t.Fatalf("expected positive monthly payment, got %d", resp.Summary.MonthlyPaymentCents)
	}
	// Average rate sits between the two refix rates.
	if resp.Summary.AverageRateBps < 300 || resp.Summary.AverageRateBps > 600 {
		t.Fatalf("average rate = %d, want within [300,600]", resp.Summary.AverageRateBps)
	}
	if resp.Summary.OriginalPrincipalCents != 12000000 {
		t.Fatalf("original principal = %d, want 12000000", resp.Summary.OriginalPrincipalCents)
	}
	if resp.Summary.NextInstallmentDate == nil {
		t.Fatalf("expected next installment date")
	}
	if resp.Summary.CurrentRefixEndDate == nil {
		t.Fatalf("expected current refix end date")
	}
	if len(resp.RefixOverview) != 2 {
		t.Fatalf("refix overview length = %d, want 2", len(resp.RefixOverview))
	}
	if resp.RefixOverview[0].RemainingPrincipalCents <= 0 {
		t.Fatalf("expected remaining principal in refix overview, got %+v", resp.RefixOverview[0])
	}
	if resp.RefixOverview[0].PrincipalPaidBps <= 0 {
		t.Fatalf("expected principal paid percent in refix overview, got %+v", resp.RefixOverview[0])
	}
}

func TestGetLoanScheduleIncludesInitialRatePeriodInRefixOverview(t *testing.T) {
	s := newLoanTestServer(t)
	cookie := loginForLoans(t, s)

	pushOps(t, s, cookie,
		opMap("o1", "product", "m1", "create", map[string]any{
			"kind": "mortgage", "name": "Home", "bank_code": "slsp", "currency": "EUR",
		}),
		opMap("o2", "loan_term", "t1", "create", map[string]any{
			"product_uuid": "m1", "principal_cents": 1420920, "annual_rate_bps": 89,
			"term_months": 72, "start_date": "2023-05-10", "amortization": "annuity", "payment_day": 10,
		}),
		opMap("o3", "loan_refix", "r1", "create", map[string]any{
			"product_uuid": "m1", "from_date": "2026-05-10", "to_date": "2029-05-10", "annual_rate_bps": 309,
		}),
	)

	rr := doJSON(t, s, http.MethodGet, "/api/loans/m1/schedule", nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("schedule: got %d (%s)", rr.Code, rr.Body.String())
	}
	var resp struct {
		RefixOverview []loan.RefixOverview `json:"refix_overview"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode schedule: %v", err)
	}
	if len(resp.RefixOverview) != 2 {
		t.Fatalf("refix overview length = %d, want 2", len(resp.RefixOverview))
	}
	if got := resp.RefixOverview[0]; got.FromDate.Format("2006-01-02") != "2023-05-10" || got.ToDate.Format("2006-01-02") != "2026-05-10" || got.AnnualRateBps != 89 {
		t.Fatalf("unexpected initial overview %+v", got)
	}
	if got := resp.RefixOverview[1]; got.FromDate.Format("2006-01-02") != "2026-05-10" || got.ToDate.Format("2006-01-02") != "2029-05-10" || got.AnnualRateBps != 309 {
		t.Fatalf("unexpected refix overview %+v", got)
	}
	if resp.RefixOverview[0].MonthsInEffect == 0 {
		t.Fatalf("expected initial overview months, got %+v", resp.RefixOverview[0])
	}
}

func TestGetLoanScheduleNotFound(t *testing.T) {
	s := newLoanTestServer(t)
	cookie := loginForLoans(t, s)

	pushOps(t, s, cookie,
		opMap("o1", "product", "m1", "create", map[string]any{
			"kind": "mortgage", "name": "Home", "bank_code": "slsp", "currency": "EUR",
		}),
	)
	rr := doJSON(t, s, http.MethodGet, "/api/loans/m1/schedule", nil, cookie)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d (%s)", rr.Code, rr.Body.String())
	}
}
