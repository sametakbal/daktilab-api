package problem

import (
	"encoding/json"
	"net/http"
)

// Detail represents an RFC 9457 Problem Details payload.
type Detail struct {
	Status int    `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// Write sends an RFC 9457 Problem Details response.
func Write(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Detail{
		Status: status,
		Title:  http.StatusText(status),
		Detail: detail,
	})
}

// WriteJSON sends a JSON payload with the given HTTP status code.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
