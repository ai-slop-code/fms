package api

import (
	"encoding/json"
	"net/http"
)

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

// WriteJSON writes payload as JSON with the given status code. It is the single
// path for JSON responses; handlers never write to w directly except when
// streaming binary content.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

// WriteError writes a standard error envelope. 4xx responses carry a specific
// client message; 5xx callers should pass a generic message and log details
// separately. The request id is read from the X-Request-Id response header set
// by the requestID middleware.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, errorEnvelope{Error: errorBody{
		Message:   msg,
		RequestID: w.Header().Get("X-Request-Id"),
	}})
}
