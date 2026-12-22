package api

import (
	"net/http"
	"strconv"

	"github.com/sametakbal/daktilab-api/internal/problem"
)

func (s *Server) handleRandomWords(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if !validLangs[lang] {
		problem.Write(w, http.StatusBadRequest, "lang: must be tr or en")
		return
	}

	count := 800
	if raw := r.URL.Query().Get("count"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			problem.Write(w, http.StatusBadRequest, "count: must be an integer")
			return
		}
		count = n
	}
	if count < 0 {
		count = 0
	}
	if count > maxWordCount {
		count = maxWordCount
	}

	rows, err := s.db.Query(r.Context(), `
		with bounds as (
			select max(n) as mx from words where lang = $1
		),
		picks as materialized (
			select 1 + floor(random() * b.mx)::int as n
			from bounds b, generate_series(1, $2)
			where b.mx is not null
		)
		select w.word from picks p join words w on w.lang = $1 and w.n = p.n`,
		lang, count,
	)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load words")
		return
	}
	defer rows.Close()

	words := make([]string, 0, count)
	for rows.Next() {
		var word string
		if err := rows.Scan(&word); err != nil {
			problem.Write(w, http.StatusInternalServerError, "Could not read words")
			return
		}
		words = append(words, word)
	}
	problem.WriteJSON(w, http.StatusOK, words)
}
