// Package api hosts the HTTP server: the router, shared response helpers, the
// global middleware chain, and infrastructure endpoints. Business handlers are
// added by later specs as methods on *Server.
package api

import (
	"database/sql"
	"log/slog"
	"net/http"
	"sync/atomic"

	"github.com/lubosbabjak/fms/backend/internal/auth"
	"github.com/lubosbabjak/fms/backend/internal/config"
	"github.com/lubosbabjak/fms/backend/internal/control"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
	"github.com/lubosbabjak/fms/backend/internal/tenant"
	"github.com/lubosbabjak/fms/backend/internal/tximport"
	"github.com/lubosbabjak/fms/backend/web"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Server holds the dependencies shared by all HTTP handlers. Later specs add
// database handles, stores, and the tenant manager.
type Server struct {
	Cfg *config.Config
	Log *slog.Logger

	ControlDB *sql.DB
	Control   *control.Store
	Tenants   *tenant.Manager
	Auth      *auth.Service
	Sync      *opsync.Registry
	TxImports *tximport.Service

	ready atomic.Bool
}

// New constructs a Server.
func New(cfg *config.Config, log *slog.Logger) *Server {
	return &Server{Cfg: cfg, Log: log}
}

// SetReady marks the server as ready to serve traffic (e.g. after migrations
// have been applied). Until called, GET /readyz returns 503.
func (s *Server) SetReady() { s.ready.Store(true) }

// Routes builds the application handler: a std http.ServeMux wrapped by the
// global middleware chain (outermost first): recoverPanic, requestID, otelhttp,
// logRequest.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)

	if s.Auth != nil {
		mux.HandleFunc("POST /api/auth/register", s.register)
		mux.HandleFunc("POST /api/auth/login", s.login)
		mux.HandleFunc("POST /api/auth/logout", s.requireSession(s.logout))
		mux.HandleFunc("GET /api/auth/me", s.requireSession(s.me))

		if s.Sync != nil {
			mux.HandleFunc("POST /api/sync/push", s.requireSession(s.syncPush))
			mux.HandleFunc("GET /api/sync/pull", s.requireSession(s.syncPull))
		}

		mux.HandleFunc("GET /api/reference/banks", s.requireSession(s.referenceBanks))

		mux.HandleFunc("GET /api/loans/{product_uuid}/schedule", s.requireSession(s.getLoanSchedule))

		if s.TxImports != nil {
			mux.HandleFunc("POST /api/imports/transactions", s.requireSession(s.previewTransactionImport))
			mux.HandleFunc("GET /api/imports/transactions/history", s.requireSession(s.listTransactionImports))
			mux.HandleFunc("GET /api/imports/transactions/{run_uuid}", s.requireSession(s.getTransactionImport))
			mux.HandleFunc("PATCH /api/imports/transactions/{run_uuid}/rows/{row_index}", s.requireSession(s.editTransactionImportRow))
			mux.HandleFunc("POST /api/imports/transactions/{run_uuid}/rows/{row_index}/reset", s.requireSession(s.resetTransactionImportRow))
			mux.HandleFunc("POST /api/imports/transactions/{run_uuid}/commit", s.requireSession(s.commitTransactionImport))
			mux.HandleFunc("POST /api/imports/transactions/{run_uuid}/discard", s.requireSession(s.discardTransactionImport))
		}
	}

	// Unknown /api/ routes return a JSON envelope; real API routes registered by
	// later specs take precedence over this catch-all.
	mux.HandleFunc("/api/", s.notFound)

	// The frontend (and SPA history fallback) is served last, at the root.
	mux.Handle("/", web.Handler())

	var h http.Handler = mux
	h = s.logRequest(h)
	h = otelhttp.NewHandler(h, "fms")
	h = s.requestID(h)
	h = s.recoverPanic(h)
	return h
}
