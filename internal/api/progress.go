package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/sametakbal/daktilab-api/internal/auth"
	"github.com/sametakbal/daktilab-api/internal/problem"
)

const maxProgressBytes = 512_000

func (s *Server) handleGetProgress(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())

	var data string
	err := s.db.QueryRow(r.Context(), `select data::text from progress_sync where user_id = $1`, uid).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load progress")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(data))
}

func (s *Server) handlePutProgress(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())

	body, err := io.ReadAll(io.LimitReader(r.Body, maxProgressBytes+1))
	if err != nil {
		problem.Write(w, http.StatusBadRequest, "Could not read body")
		return
	}
	if len(body) > maxProgressBytes {
		problem.Write(w, http.StatusRequestEntityTooLarge, "Progress is too large")
		return
	}

	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		problem.Write(w, http.StatusBadRequest, "Progress must be a JSON object")
		return
	}

	_, err = s.db.Exec(r.Context(), `
		insert into progress_sync (user_id, data, updated_at) values ($1, $2::jsonb, now())
		on conflict (user_id) do update set data = excluded.data, updated_at = excluded.updated_at`,
		uid, string(trimmed),
	)
	if err != nil {
		problem.Write(w, http.StatusBadRequest, "Progress must be a JSON object")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
