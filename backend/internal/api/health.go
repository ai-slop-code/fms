package api

import "net/http"

// healthz reports liveness; it has no dependencies.
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readyz reports readiness. It returns 503 until the server has been marked
// ready (e.g. once migrations have been applied) and the control DB is reachable.
func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	if !s.ready.Load() {
		WriteError(w, http.StatusServiceUnavailable, "not ready")
		return
	}
	if s.ControlDB != nil {
		if err := s.ControlDB.PingContext(r.Context()); err != nil {
			WriteError(w, http.StatusServiceUnavailable, "control database unreachable")
			return
		}
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// notFound handles unmatched /api/ routes with a JSON error envelope.
func (s *Server) notFound(w http.ResponseWriter, _ *http.Request) {
	WriteError(w, http.StatusNotFound, "not found")
}
