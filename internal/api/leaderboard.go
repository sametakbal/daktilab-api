package api

import (
	"net/http"
	"strconv"

	"github.com/sametakbal/daktilab-api/internal/problem"
)

type leaderboardEntry struct {
	Username string  `json:"username"`
	Value    float64 `json:"value"`
}

func (s *Server) handleLeaderboardWPM(w http.ResponseWriter, r *http.Request) {
	layout := r.URL.Query().Get("layout")
	if !validLayouts[layout] {
		problem.Write(w, http.StatusBadRequest, "layout: must be one of tr-q, tr-f, en-us")
		return
	}
	limit, ok := parseLimit(r.URL.Query().Get("limit"), 50, 1, 100)
	if !ok {
		problem.Write(w, http.StatusBadRequest, "limit: must be between 1 and 100")
		return
	}

	rows, err := s.db.Query(r.Context(), `
		select p.username, b.best_wpm::float8 as value
		from personal_bests b join profiles p on p.id = b.user_id
		where b.layout = $1 order by b.best_wpm desc, b.achieved_at limit $2`,
		layout, limit,
	)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load leaderboard")
		return
	}
	defer rows.Close()

	entries := make([]leaderboardEntry, 0)
	for rows.Next() {
		var e leaderboardEntry
		if err := rows.Scan(&e.Username, &e.Value); err != nil {
			problem.Write(w, http.StatusInternalServerError, "Could not read leaderboard")
			return
		}
		entries = append(entries, e)
	}
	problem.WriteJSON(w, http.StatusOK, entries)
}

func (s *Server) handleLeaderboardStreak(w http.ResponseWriter, r *http.Request) {
	limit, ok := parseLimit(r.URL.Query().Get("limit"), 50, 1, 100)
	if !ok {
		problem.Write(w, http.StatusBadRequest, "limit: must be between 1 and 100")
		return
	}

	rows, err := s.db.Query(r.Context(), `
		select p.username, s.longest_streak::float8 as value
		from user_stats s join profiles p on p.id = s.user_id
		order by s.longest_streak desc, s.updated_at limit $1`,
		limit,
	)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load leaderboard")
		return
	}
	defer rows.Close()

	entries := make([]leaderboardEntry, 0)
	for rows.Next() {
		var e leaderboardEntry
		if err := rows.Scan(&e.Username, &e.Value); err != nil {
			problem.Write(w, http.StatusInternalServerError, "Could not read leaderboard")
			return
		}
		entries = append(entries, e)
	}
	problem.WriteJSON(w, http.StatusOK, entries)
}

func parseLimit(raw string, def, minVal, maxVal int) (int, bool) {
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < minVal || n > maxVal {
		return 0, false
	}
	return n, true
}
