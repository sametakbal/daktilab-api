package api

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/sametakbal/daktilab-api/internal/auth"
	"github.com/sametakbal/daktilab-api/internal/problem"
)

const (
	passageChars    = 2500
	minPassageChars = 200
	maxScore        = 250
	maxWordCount    = 1000
)

var (
	validLangs   = map[string]bool{"tr": true, "en": true}
	validLayouts = map[string]bool{"tr-q": true, "tr-f": true, "en-us": true}
)

type startTestReq struct {
	Lang   string `json:"lang"`
	Layout string `json:"layout"`
}

type startTestRes struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type finishTestReq struct {
	Typed    *string `json:"typed"`
	Accuracy float64 `json:"accuracy"`
}

func (s *Server) handleStartTest(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())

	var body startTestReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		problem.Write(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if !validLangs[body.Lang] || !validLayouts[body.Layout] {
		problem.Write(w, http.StatusBadRequest, "Invalid language or layout")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not start test")
		return
	}
	defer tx.Rollback(r.Context())

	var hasProfile bool
	if err := tx.QueryRow(r.Context(), `select exists (select 1 from profiles where id = $1)`, uid).Scan(&hasProfile); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not verify profile")
		return
	}
	if !hasProfile {
		problem.Write(w, http.StatusForbidden, "Pick a username first")
		return
	}

	_, _ = tx.Exec(r.Context(), `delete from test_runs where user_id = $1 and started_at < now() - interval '1 day'`, uid)

	rows, err := tx.Query(r.Context(), `
		with picks as materialized (
			select 1 + floor(random() * b.mx)::int as n
			from (select max(n) as mx from words where lang = $1) b, generate_series(1, $3)
			where b.mx is not null
		)
		select w.word from (select distinct w.word from picks p join words w on w.lang = $1 and w.n = p.n) w
		where $2 <> 'en-us' or w.word ~ '^[a-z]+$'
		order by random()`,
		body.Lang, body.Layout, maxWordCount,
	)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not pick words")
		return
	}
	defer rows.Close()

	var text strings.Builder
	text.Grow(passageChars + 32)
	for rows.Next() {
		var wWord string
		if err := rows.Scan(&wWord); err != nil {
			problem.Write(w, http.StatusInternalServerError, "Could not read words")
			return
		}
		if text.Len() >= passageChars {
			break
		}
		if text.Len() > 0 {
			text.WriteByte(' ')
		}
		text.WriteString(wWord)
	}
	rows.Close()

	if utf8.RuneCountInString(text.String()) < minPassageChars {
		problem.Write(w, http.StatusBadRequest, "Not enough words for this language")
		return
	}

	var id string
	if err := tx.QueryRow(r.Context(),
		`insert into test_runs (user_id, lang, layout, passage) values ($1, $2, $3, $4) returning id::text`,
		uid, body.Lang, body.Layout, text.String(),
	).Scan(&id); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not create test run")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not start test")
		return
	}

	problem.WriteJSON(w, http.StatusOK, startTestRes{ID: id, Text: text.String()})
}

func (s *Server) handleFinishTest(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())
	runID := r.PathValue("id")

	var body finishTestReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64_000)).Decode(&body); err != nil || body.Typed == nil {
		problem.Write(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	typed := *body.Typed

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not finish test")
		return
	}
	defer tx.Rollback(r.Context())

	var layout, passage string
	var finished bool
	var elapsedSeconds float64
	err = tx.QueryRow(r.Context(), `
		select layout, passage, finished_at is not null as finished,
		       extract(epoch from now() - started_at)::float8 as elapsed_seconds
		from test_runs where id = $1::uuid and user_id = $2 for update`,
		runID, uid,
	).Scan(&layout, &passage, &finished, &elapsedSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		problem.Write(w, http.StatusNotFound, "Unknown test")
		return
	}
	if err != nil {
		problem.Write(w, http.StatusBadRequest, "Unknown test")
		return
	}

	if finished {
		problem.Write(w, http.StatusConflict, "Test already submitted")
		return
	}
	if elapsedSeconds < 59 {
		problem.Write(w, http.StatusBadRequest, "Test finished too early")
		return
	}
	if elapsedSeconds > 2*60*60 {
		problem.Write(w, http.StatusBadRequest, "Test expired")
		return
	}
	if utf8.RuneCountInString(typed) > utf8.RuneCountInString(passage) {
		problem.Write(w, http.StatusBadRequest, "Typed text is longer than the passage")
		return
	}

	score := CorrectWords(passage, typed)
	if score > maxScore {
		problem.Write(w, http.StatusBadRequest, "Implausible score")
		return
	}

	acc := 0.0
	if !math.IsNaN(body.Accuracy) && !math.IsInf(body.Accuracy, 0) {
		acc = math.Max(0, math.Min(100, body.Accuracy))
	}
	today := time.Now().UTC().Format("2006-01-02")

	if _, err := tx.Exec(r.Context(), `update test_runs set finished_at = now(), score = $1 where id = $2::uuid`, score, runID); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not save test run")
		return
	}
	if _, err := tx.Exec(r.Context(),
		`insert into daily_test_scores (user_id, layout, test_date, wpm, accuracy) values ($1, $2, $3::date, $4, $5)`,
		uid, layout, today, score, acc,
	); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not record score")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		insert into personal_bests (user_id, layout, best_wpm, best_accuracy, achieved_at) values ($1, $2, $3, $4, now())
		on conflict (user_id, layout) do update
		  set best_wpm = excluded.best_wpm, best_accuracy = excluded.best_accuracy, achieved_at = excluded.achieved_at
		  where personal_bests.best_wpm < excluded.best_wpm`,
		uid, layout, score, acc,
	); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not update personal best")
		return
	}

	streak, err := streakEndingOn(r.Context(), tx, uid, time.Now().UTC())
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not update streak")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		insert into user_stats (user_id, current_streak, longest_streak, last_practice_date, updated_at)
		values ($1, $2, $2, $3::date, now())
		on conflict (user_id) do update
		  set current_streak = excluded.current_streak,
		      longest_streak = greatest(user_stats.longest_streak, excluded.current_streak),
		      last_practice_date = excluded.last_practice_date,
		      updated_at = excluded.updated_at`,
		uid, streak, today,
	); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not update user stats")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not finish test")
		return
	}
	problem.WriteJSON(w, http.StatusOK, map[string]int{"score": score})
}

func streakEndingOn(ctx context.Context, tx pgx.Tx, uid string, nowUTC time.Time) (int, error) {
	day := time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), 0, 0, 0, 0, time.UTC)
	rows, err := tx.Query(ctx, `
		select distinct test_date from daily_test_scores
		where user_id = $1 and test_date <= $2::date order by test_date desc limit 3660`,
		uid, day.Format("2006-01-02"),
	)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	streak := 0
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			return 0, err
		}
		expected := day.AddDate(0, 0, -streak)
		if d.Year() != expected.Year() || d.Month() != expected.Month() || d.Day() != expected.Day() {
			break
		}
		streak++
	}
	return streak, rows.Err()
}
