package api

import (
	"net/http"
	"strconv"

	"github.com/lubosbabjak/fms/backend/internal/auth"
	opsync "github.com/lubosbabjak/fms/backend/internal/sync"
)

type syncPushRequest struct {
	DeviceUUID string      `json:"device_uuid"`
	Ops        []opsync.Op `json:"ops"`
}

// syncPush accepts a batch of client ops, applies them against the caller's
// tenant DB and returns per-op results (03-sync-substrate §5.1).
func (s *Server) syncPush(w http.ResponseWriter, r *http.Request) {
	var req syncPushRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.DeviceUUID == "" {
		WriteError(w, http.StatusBadRequest, "device_uuid is required")
		return
	}
	for _, op := range req.Ops {
		if op.OpID == "" || op.HLC == "" || op.EntityKind == "" || op.EntityUUID == "" || op.OpType == "" {
			WriteError(w, http.StatusBadRequest, "each op requires op_id, hlc, entity_kind, entity_uuid and op_type")
			return
		}
		switch op.OpType {
		case opsync.OpCreate, opsync.OpUpdate, opsync.OpDelete:
		default:
			WriteError(w, http.StatusBadRequest, "op_type must be create, update or delete")
			return
		}
	}

	h := auth.Tenant(r.Context())
	if h == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	resp, err := opsync.Push(r.Context(), h.DB, s.Sync, auth.UserID(r.Context()), req.DeviceUUID, req.Ops)
	if err != nil {
		s.Log.Error("sync push failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	WriteJSON(w, http.StatusOK, resp)
}

// syncPull returns ops with seq greater than the since cursor and advances the
// device's sync cursor (03-sync-substrate §5.2).
func (s *Server) syncPull(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	var since int64
	if raw := q.Get("since"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			WriteError(w, http.StatusBadRequest, "since must be a non-negative integer")
			return
		}
		since = v
	}

	deviceUUID := q.Get("device_uuid")
	if deviceUUID == "" {
		WriteError(w, http.StatusBadRequest, "device_uuid is required")
		return
	}

	h := auth.Tenant(r.Context())
	if h == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	resp, err := opsync.Pull(r.Context(), h.DB, auth.UserID(r.Context()), deviceUUID, since, opsync.DefaultPullLimit)
	if err != nil {
		s.Log.Error("sync pull failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	WriteJSON(w, http.StatusOK, resp)
}
