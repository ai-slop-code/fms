package api

import (
	"net/http"

	"github.com/lubosbabjak/fms/backend/internal/auth"
	"github.com/lubosbabjak/fms/backend/internal/store"
)

type banksResponse struct {
	Banks []store.Bank `json:"banks"`
}

// referenceBanks returns the read-only bank registry seeded into the tenant DB
// (05-products-and-ledger §6.4). It is the single read-only REST endpoint this
// feature adds and carries no tenant financial data.
func (s *Server) referenceBanks(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	banks, err := store.NewStore(h.DB).ListBanks(r.Context())
	if err != nil {
		s.Log.Error("list banks failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	WriteJSON(w, http.StatusOK, banksResponse{Banks: banks})
}
