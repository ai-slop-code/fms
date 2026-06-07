package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/lubosbabjak/fms/backend/internal/auth"
	"github.com/lubosbabjak/fms/backend/internal/tximport"
)

func (s *Server) previewTransactionImport(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil || s.TxImports == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.Cfg.ImportMaxUploadBytes+1024*1024)
	if err := r.ParseMultipartForm(s.Cfg.ImportMaxUploadBytes + 1024*1024); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	productUUID := r.FormValue("product_uuid")
	file, header, err := r.FormFile("file")
	if err != nil {
		WriteError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()

	preview, err := s.TxImports.Preview(r.Context(), h, tximport.PreviewInput{
		ProductUUID: productUUID,
		FileName:    header.Filename,
		ContentType: header.Header.Get("Content-Type"),
		File:        file,
	})
	if err != nil {
		s.writeImportError(w, r, "transaction_import_preview", productUUID, err)
		return
	}
	s.auditImport(r, "transaction_import_preview", preview.Run.UUID, "success")
	WriteJSON(w, http.StatusOK, preview)
}

func (s *Server) getTransactionImport(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil || s.TxImports == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	page := 1
	pageSize := 100
	if raw := r.URL.Query().Get("page"); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			page = value
		}
	}
	if raw := r.URL.Query().Get("page_size"); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			pageSize = value
		}
	}
	runPage, err := s.TxImports.GetRun(r.Context(), h, r.PathValue("run_uuid"), page, pageSize)
	if err != nil {
		s.writeImportError(w, r, "transaction_import_get", r.PathValue("run_uuid"), err)
		return
	}
	WriteJSON(w, http.StatusOK, runPage)
}

func (s *Server) editTransactionImportRow(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil || s.TxImports == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	var req tximport.EditRowInput
	if !decodeJSON(w, r, &req) {
		return
	}
	rowIndex, err := strconv.Atoi(r.PathValue("row_index"))
	if err != nil || rowIndex < 0 {
		WriteError(w, http.StatusBadRequest, "invalid row index")
		return
	}
	runPage, err := s.TxImports.EditRow(r.Context(), h, r.PathValue("run_uuid"), rowIndex, req)
	if err != nil {
		s.writeImportError(w, r, "transaction_import_row_edit", r.PathValue("run_uuid"), err)
		return
	}
	WriteJSON(w, http.StatusOK, runPage)
}

func (s *Server) resetTransactionImportRow(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil || s.TxImports == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	rowIndex, err := strconv.Atoi(r.PathValue("row_index"))
	if err != nil || rowIndex < 0 {
		WriteError(w, http.StatusBadRequest, "invalid row index")
		return
	}
	runPage, err := s.TxImports.ResetRow(r.Context(), h, r.PathValue("run_uuid"), rowIndex)
	if err != nil {
		s.writeImportError(w, r, "transaction_import_row_reset", r.PathValue("run_uuid"), err)
		return
	}
	WriteJSON(w, http.StatusOK, runPage)
}

func (s *Server) listTransactionImports(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil || s.TxImports == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			limit = value
		}
	}
	runs, err := s.TxImports.ListHistory(r.Context(), h, r.URL.Query().Get("product_uuid"), limit)
	if err != nil {
		s.writeImportError(w, r, "transaction_import_history", r.URL.Query().Get("product_uuid"), err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) commitTransactionImport(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil || s.TxImports == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	runUUID := r.PathValue("run_uuid")
	result, err := s.TxImports.Commit(r.Context(), h, runUUID)
	if err != nil {
		s.writeImportError(w, r, "transaction_import_commit", runUUID, err)
		return
	}
	s.auditImport(r, "transaction_import_commit", runUUID, "success")
	WriteJSON(w, http.StatusOK, result)
}

func (s *Server) discardTransactionImport(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil || s.TxImports == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	runUUID := r.PathValue("run_uuid")
	if err := s.TxImports.Discard(r.Context(), h, runUUID); err != nil {
		s.writeImportError(w, r, "transaction_import_discard", runUUID, err)
		return
	}
	s.auditImport(r, "transaction_import_discard", runUUID, "success")
	WriteJSON(w, http.StatusNoContent, nil)
}

func (s *Server) writeImportError(w http.ResponseWriter, r *http.Request, action, target string, err error) {
	var validation *tximport.ValidationError
	switch {
	case errors.Is(err, tximport.ErrNotFound):
		WriteError(w, http.StatusNotFound, "import run not found")
	case errors.As(err, &validation):
		WriteError(w, http.StatusBadRequest, validation.Error())
	case errors.Is(err, sql.ErrNoRows):
		WriteError(w, http.StatusNotFound, "import row not found")
	default:
		s.Log.Error(action+" failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
	}
	s.auditImport(r, action, target, "failure")
}

func (s *Server) auditImport(r *http.Request, action, target, outcome string) {
	if s.Control == nil {
		return
	}
	actorID := sql.NullInt64{Int64: auth.UserID(r.Context()), Valid: auth.UserID(r.Context()) != 0}
	_ = s.Control.Audit(r.Context(), actorID, action, "transaction_import", target, outcome, clientIP(r))
}