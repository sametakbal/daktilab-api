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
	passageChars       = 2500
	minPassageChars    = 200
	maxScore           = 250
	maxWordCount       = 1000
	initialChunkWords  = 35
	nextChunkWords     = 30
	maxBeginDelaySec   = 300.0 // 5 minutes to press the first key after clicking Start
	minFinishSec       = 58.5
	maxFinishSec       = 72.0
	chunkPrefetchChars = 180 // client may request next chunk when within ~180 runes of end
	maxChunkRateCPS    = 32.0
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
	Done bool   `json:"done"`
}

type chunkTestReq struct {
	TypedChars int `json:"typedChars"`
}

type chunkTestRes struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

type finishTestReq struct {
	Mode   string     `json:"mode"`
	Events []KeyEvent `json:"events"`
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

	// Clean up old runs and invalidate any unfinished concurrent run (prevents parallel test farming).
	_, _ = tx.Exec(r.Context(), `delete from test_runs where user_id = $1 and started_at < now() - interval '1 day'`, uid)
	_, _ = tx.Exec(r.Context(), `update test_runs set invalidated = true where user_id = $1 and finished_at is null and not invalidated`, uid)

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

	fullPassage := text.String()
	if utf8.RuneCountInString(fullPassage) < minPassageChars {
		problem.Write(w, http.StatusBadRequest, "Not enough words for this language")
		return
	}

	firstChunk, revealedWords, done := passageSlice(fullPassage, 0, initialChunkWords)
	initialLog, _ := json.Marshal([]chunkRecord{{Words: revealedWords, Chars: 0, AtMs: 0}})

	var id string
	if err := tx.QueryRow(r.Context(),
		`insert into test_runs (user_id, lang, layout, passage, revealed_words, chunk_log)
		 values ($1, $2, $3, $4, $5, $6::jsonb) returning id::text`,
		uid, body.Lang, body.Layout, fullPassage, revealedWords, string(initialLog),
	).Scan(&id); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not create test run")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not start test")
		return
	}

	problem.WriteJSON(w, http.StatusOK, startTestRes{ID: id, Text: firstChunk, Done: done})
}

// handleBeginTest stamps the server-side first-keystroke time so the 60-second clock
// starts when the user begins typing (with a strict 5-minute idle limit after test creation).
func (s *Server) handleBeginTest(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())
	runID := r.PathValue("id")

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not begin test")
		return
	}
	defer tx.Rollback(r.Context())

	var finished, invalidated, alreadyBegan bool
	var createdAgeSec float64
	err = tx.QueryRow(r.Context(), `
		select finished_at is not null,
		       invalidated,
		       began_at is not null,
		       extract(epoch from now() - started_at)::float8
		from test_runs where id = $1::uuid and user_id = $2 for update`,
		runID, uid,
	).Scan(&finished, &invalidated, &alreadyBegan, &createdAgeSec)
	if errors.Is(err, pgx.ErrNoRows) {
		problem.Write(w, http.StatusNotFound, "Unknown test")
		return
	}
	if err != nil {
		problem.Write(w, http.StatusBadRequest, "Unknown test")
		return
	}
	if finished || invalidated {
		problem.Write(w, http.StatusConflict, "Test is no longer active")
		return
	}
	if alreadyBegan {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if createdAgeSec > maxBeginDelaySec {
		_, _ = tx.Exec(r.Context(), `update test_runs set invalidated = true where id = $1::uuid`, runID)
		_ = tx.Commit(r.Context())
		problem.Write(w, http.StatusBadRequest, "Test expired before starting")
		return
	}

	if _, err := tx.Exec(r.Context(), `update test_runs set began_at = now() where id = $1::uuid`, runID); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not begin test")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not begin test")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleNextChunk progressively reveals the next slice of words only as the user types
// close to the end of the currently revealed text, stamping the server delivery time.
func (s *Server) handleNextChunk(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())
	runID := r.PathValue("id")

	var body chunkTestReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || body.TypedChars < 0 {
		problem.Write(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load next chunk")
		return
	}
	defer tx.Rollback(r.Context())

	var passage, chunkLogJSON string
	var revealedWords int
	var finished, invalidated, hasBegan bool
	var elapsedSec, createdAgeSec float64
	err = tx.QueryRow(r.Context(), `
		select passage, revealed_words, chunk_log::text,
		       finished_at is not null, invalidated, began_at is not null,
		       extract(epoch from now() - coalesce(began_at, started_at))::float8,
		       extract(epoch from now() - started_at)::float8
		from test_runs where id = $1::uuid and user_id = $2 for update`,
		runID, uid,
	).Scan(&passage, &revealedWords, &chunkLogJSON, &finished, &invalidated, &hasBegan, &elapsedSec, &createdAgeSec)
	if errors.Is(err, pgx.ErrNoRows) {
		problem.Write(w, http.StatusNotFound, "Unknown test")
		return
	}
	if err != nil {
		problem.Write(w, http.StatusBadRequest, "Unknown test")
		return
	}
	if finished || invalidated {
		problem.Write(w, http.StatusConflict, "Test is no longer active")
		return
	}
	if !hasBegan {
		if createdAgeSec > maxBeginDelaySec {
			problem.Write(w, http.StatusBadRequest, "Test expired")
			return
		}
		_, _ = tx.Exec(r.Context(), `update test_runs set began_at = now() where id = $1::uuid`, runID)
		elapsedSec = 0
	}
	if elapsedSec > maxFinishSec {
		problem.Write(w, http.StatusBadRequest, "Test expired")
		return
	}

	_, revealedChars := passagePrefix(passage, revealedWords)

	// Require the client to be reasonably close to the end of the revealed buffer before releasing more.
	if body.TypedChars+chunkPrefetchChars < revealedChars {
		problem.Write(w, http.StatusTooManyRequests, "Chunk requested too early")
		return
	}
	// Prevent rapid prefetch farming: revealed characters cannot outpace a 32 chars/sec ceiling.
	if float64(body.TypedChars) > (elapsedSec+2.0)*maxChunkRateCPS {
		problem.Write(w, http.StatusTooManyRequests, "Chunk rate exceeded")
		return
	}

	nextText, newRevealedWords, done := passageSlice(passage, revealedWords, nextChunkWords)
	if nextText == "" {
		problem.WriteJSON(w, http.StatusOK, chunkTestRes{Text: "", Done: true})
		return
	}

	var chunks []chunkRecord
	_ = json.Unmarshal([]byte(chunkLogJSON), &chunks)
	// Next chunk begins after the space separating the previous revealed prefix from nextText.
	chunks = append(chunks, chunkRecord{
		Words: newRevealedWords,
		Chars: revealedChars + 1,
		AtMs:  int64(math.Round(elapsedSec * 1000)),
	})
	updatedLog, _ := json.Marshal(chunks)

	if _, err := tx.Exec(r.Context(),
		`update test_runs set revealed_words = $1, chunk_log = $2::jsonb where id = $3::uuid`,
		newRevealedWords, string(updatedLog), runID,
	); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not update chunk state")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not load next chunk")
		return
	}

	problem.WriteJSON(w, http.StatusOK, chunkTestRes{Text: nextText, Done: done})
}

func (s *Server) handleFinishTest(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserID(r.Context())
	runID := r.PathValue("id")

	var body finishTestReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512_000)).Decode(&body); err != nil {
		problem.Write(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not finish test")
		return
	}
	defer tx.Rollback(r.Context())

	var layout, passage, chunkLogJSON string
	var revealedWords int
	var finished, invalidated bool
	var elapsedSeconds float64
	err = tx.QueryRow(r.Context(), `
		select layout, passage, revealed_words, chunk_log::text,
		       finished_at is not null as finished,
		       invalidated,
		       extract(epoch from now() - coalesce(began_at, started_at))::float8 as elapsed_seconds
		from test_runs where id = $1::uuid and user_id = $2 for update`,
		runID, uid,
	).Scan(&layout, &passage, &revealedWords, &chunkLogJSON, &finished, &invalidated, &elapsedSeconds)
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
	if invalidated {
		problem.Write(w, http.StatusConflict, "Test was invalidated")
		return
	}
	if elapsedSeconds < minFinishSec {
		problem.Write(w, http.StatusBadRequest, "Test finished too early")
		return
	}
	if elapsedSeconds > maxFinishSec {
		_, _ = tx.Exec(r.Context(), `update test_runs set invalidated = true where id = $1::uuid`, runID)
		_ = tx.Commit(r.Context())
		problem.Write(w, http.StatusBadRequest, "Test expired")
		return
	}

	var chunks []chunkRecord
	_ = json.Unmarshal([]byte(chunkLogJSON), &chunks)
	_, revealedChars := passagePrefix(passage, revealedWords)

	res, err := ReplayAndVerify(passage, revealedChars, chunks, body.Mode, body.Events)
	if err != nil {
		// One-strike per run: prevent attackers from probing/tweaking payloads against the same run ID.
		_, _ = tx.Exec(r.Context(), `update test_runs set invalidated = true where id = $1::uuid`, runID)
		_ = tx.Commit(r.Context())
		problem.Write(w, http.StatusBadRequest, err.Error())
		return
	}

	score := res.Score
	acc := res.Accuracy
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
	problem.WriteJSON(w, http.StatusOK, map[string]any{"score": score, "accuracy": acc})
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
