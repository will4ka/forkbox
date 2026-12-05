package api

import (
	"encoding/json"
	"net/http"
)

// Stable error codes of the Control API.
const (
	CodeNotFound     = "not_found"
	CodeInvalid      = "invalid"
	CodeConflict     = "conflict"
	CodeUnavailable  = "unavailable"
	CodeInternal     = "internal"
	CodeUnsupported  = "unsupported"
	CodeForbidden    = "forbidden"
	CodeUnauthorized = "unauthorized"
)

// Error is the error object of the API envelope.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// errorEnvelope is the wire shape: {"error":{...}}.
type errorEnvelope struct {
	Error Error `json:"error"`
}

// WriteError writes a JSON error envelope with the given HTTP status.
func WriteError(w http.ResponseWriter, status int, code, msg string) {
	WriteJSON(w, status, errorEnvelope{Error: Error{Code: code, Message: msg}})
}

// WriteJSON writes v as JSON with the given HTTP status. HTML escaping is
// disabled so that URLs and config fragments survive unchanged.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
