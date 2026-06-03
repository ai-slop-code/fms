// Package api hosts the HTTP server: the router, shared response helpers, the
// global middleware chain, and infrastructure endpoints. Business handlers are
// added by later specs as methods on *Server.
package api

import (
	"log/slog"
	"net/http"
	"sync/atomic"

	"github.com/lubosbabjak/fms/backend/internal/config"
	"github.com/lubosbabjak/fms/backend/web"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Server holds the dependencies shared by all HTTP handlers. Later specs add
// database handles, stores, and the tenant manager.
type Server struct {
	Cfg *config.Config
	Log *slog.Logger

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
