package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sametakbal/daktilab-api/internal/auth"
	"github.com/sametakbal/daktilab-api/internal/problem"
)

var usernameRe = regexp.MustCompile(`^[\p{L}\p{N}_.-]{3,24}$`)

type profileDTO struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type meDTO struct {
	ID      string      `json:"id"`
	Email   *string     `json:"email"`
	Profile *profileDTO `json:"profile"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())

	var email *string
	err := s.db.QueryRow(r.Context(), `
		select coalesce(u.email, (select i.email from user_identities i where i.user_id = u.id limit 1))
		from users u where u.id = $1`, uid).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		problem.Write(w, http.StatusUnauthorized, "Account no longer exists")
		return
	}
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load account")
		return
	}

	prof, err := s.loadProfile(r, uid)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load profile")
		return
	}

	problem.WriteJSON(w, http.StatusOK, meDTO{
		ID:      uid,
		Email:   email,
		Profile: prof,
	})
}

func (s *Server) handleSetUsername(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())

	var body struct {
		Username string `json:"username"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		problem.Write(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if !usernameRe.MatchString(body.Username) {
		problem.Write(w, http.StatusBadRequest, "username: 3-24 letters, digits, '.', '_' or '-'")
		return
	}

	_, err := s.db.Exec(r.Context(), `
		insert into profiles (id, username) values ($1, $2)
		on conflict (id) do update set username = excluded.username`,
		uid, body.Username,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			problem.Write(w, http.StatusConflict, "Username is taken")
			return
		}
		problem.Write(w, http.StatusInternalServerError, "Could not save username")
		return
	}

	prof, err := s.loadProfile(r, uid)
	if err != nil || prof == nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load profile")
		return
	}
	problem.WriteJSON(w, http.StatusOK, prof)
}

func (s *Server) loadProfile(r *http.Request, uid string) (*profileDTO, error) {
	var p profileDTO
	err := s.db.QueryRow(r.Context(), `select id::text, username from profiles where id = $1`, uid).Scan(&p.ID, &p.Username)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
