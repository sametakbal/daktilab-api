package api

import (
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// KeyEvent captures a single keystroke recorded during a ranked test.
type KeyEvent struct {
	T  int64  `json:"t"`  // ms since first keystroke
	D  int64  `json:"d"`  // hold duration in ms (keyup - keydown)
	K  string `json:"k"`  // single NFC character or "Backspace"
	C  string `json:"c"`  // KeyboardEvent.code (may be empty on virtual keyboards)
	Tr bool   `json:"tr"` // KeyboardEvent.isTrusted
}

type chunkRecord struct {
	Words int   `json:"words"`
	Chars int   `json:"chars"` // starting rune offset of this chunk in passage
	AtMs  int64 `json:"atMs"`  // server-measured ms since began_at when this chunk was released
}

type replayResult struct {
	Typed             string
	Score             int
	Accuracy          float64
	Keystrokes        int
	CorrectKeystrokes int
}

const (
	maxEventsPerRun      = 4000
	maxEventTimestampMs  = 61_500
	maxFirstEventMs      = 250
	minHumanSpanMs       = 15_000
	chunkClockGraceMs    = 2_500
	burstWindowKeys      = 40
	minBurstWindowMs     = 1_200 // 40 keys in 1.2s = ~33.3 chars/s (~400 WPM)
	minBiometricSamples  = 30
	minIKICV             = 0.08
	minIKIStddevMs       = 8.0
	minHoldValidRatio    = 0.60
	minHoldStddevMs      = 2.0
	maxSameKeyFastPairs  = 5
	minSameKeyIntervalMs = 20
)

var (
	ErrUntrustedInput   = errors.New("Untrusted input detected")
	ErrInvalidTelemetry = errors.New("Invalid keystroke telemetry")
	ErrBotBehavior      = errors.New("Automated typing behavior detected")
	ErrChunkViolation   = errors.New("Input preceded server passage delivery")
)

// ReplayAndVerify replays the client's keystroke log against the server passage,
// computes the authoritative score and accuracy, and runs anti-cheat checks.
func ReplayAndVerify(passage string, revealedChars int, chunks []chunkRecord, mode string, events []KeyEvent) (replayResult, error) {
	if mode != "stop" && mode != "continue" {
		return replayResult{}, ErrInvalidTelemetry
	}
	if len(events) == 0 {
		return replayResult{Accuracy: 100}, nil
	}
	if len(events) > maxEventsPerRun {
		return replayResult{}, ErrInvalidTelemetry
	}

	passageRunes := []rune(norm.NFC.String(passage))
	if revealedChars <= 0 || revealedChars > len(passageRunes) {
		revealedChars = len(passageRunes)
	}

	// Track the first event timestamp at which pos reaches each chunk's starting rune offset.
	chunkFirstT := make([]int64, len(chunks))
	for i := range chunkFirstT {
		chunkFirstT[i] = -1
	}

	typed := make([]rune, 0, min(len(events), len(passageRunes)))
	pos := 0
	keystrokes := 0
	correctKeystrokes := 0
	var prevT int64 = -1

	for i, ev := range events {
		if !ev.Tr {
			return replayResult{}, ErrUntrustedInput
		}
		if ev.T < 0 || ev.T > maxEventTimestampMs {
			return replayResult{}, ErrInvalidTelemetry
		}
		if i == 0 && ev.T > maxFirstEventMs {
			return replayResult{}, ErrInvalidTelemetry
		}
		if prevT >= 0 && ev.T < prevT {
			return replayResult{}, ErrInvalidTelemetry
		}
		if ev.D < 0 || ev.D > 10_000 {
			return replayResult{}, ErrInvalidTelemetry
		}
		prevT = ev.T

		if ev.K == "Backspace" {
			if mode == "continue" && pos > 0 {
				pos--
				typed = typed[:pos]
			}
			continue
		}

		normKey := norm.NFC.String(ev.K)
		if utf8.RuneCountInString(normKey) != 1 {
			return replayResult{}, ErrInvalidTelemetry
		}
		ch, _ := utf8.DecodeRuneInString(normKey)

		if pos >= len(passageRunes) {
			break
		}
		if pos >= revealedChars {
			return replayResult{}, ErrChunkViolation
		}

		// Record when typing enters each server-delivered chunk.
		for ci, c := range chunks {
			if chunkFirstT[ci] < 0 && pos >= c.Chars {
				chunkFirstT[ci] = ev.T
			}
		}

		expected := passageRunes[pos]
		keystrokes++
		if ch == expected {
			correctKeystrokes++
			typed = append(typed, ch)
			pos++
		} else if mode == "continue" {
			typed = append(typed, ch)
			pos++
		}
	}

	// Verify chunk wall-clock ordering: keystrokes for chunk N cannot predate its server delivery.
	for ci, c := range chunks {
		if c.Chars == 0 || chunkFirstT[ci] < 0 {
			continue
		}
		if chunkFirstT[ci]+chunkClockGraceMs < c.AtMs {
			return replayResult{}, ErrChunkViolation
		}
	}

	typedStr := string(typed)
	score := CorrectWords(passage, typedStr)
	if score > maxScore {
		return replayResult{}, ErrBotBehavior
	}

	acc := 100.0
	if keystrokes > 0 {
		acc = (float64(correctKeystrokes) / float64(keystrokes)) * 100.0
	}

	if err := verifyBiometrics(events, score); err != nil {
		return replayResult{}, err
	}

	return replayResult{
		Typed:             typedStr,
		Score:             score,
		Accuracy:          math.Round(acc*10) / 10,
		Keystrokes:        keystrokes,
		CorrectKeystrokes: correctKeystrokes,
	}, nil
}

func verifyBiometrics(events []KeyEvent, score int) error {
	n := len(events)
	if n < 2 {
		return nil
	}

	// 1. Span check: cannot dump >= 10 words in a tiny burst and wait out the clock.
	span := events[n-1].T - events[0].T
	if score >= 10 && span < minHumanSpanMs {
		return ErrBotBehavior
	}

	// 2. Superhuman rolling window burst check (40 keys in < 1.2s => > 400 WPM sustained).
	if n >= burstWindowKeys {
		for i := burstWindowKeys - 1; i < n; i++ {
			if events[i].T-events[i-(burstWindowKeys-1)].T < minBurstWindowMs {
				return ErrBotBehavior
			}
		}
	}

	// 3. Inter-key interval (IKI) analysis: paste bursts, same-key physics, and robotic constant intervals.
	var activeIKIs []float64
	consecFast := 0
	totalFast := 0
	sameKeyFast := 0

	for i := 1; i < n; i++ {
		iki := events[i].T - events[i-1].T
		if iki < 5 {
			consecFast++
			if consecFast >= 10 {
				return ErrBotBehavior
			}
		} else {
			consecFast = 0
		}
		if iki < 8 {
			totalFast++
		}
		if events[i].K == events[i-1].K && events[i].K != "Backspace" && iki < minSameKeyIntervalMs {
			sameKeyFast++
		}
		if iki > 0 && iki <= 1500 {
			activeIKIs = append(activeIKIs, float64(iki))
		}
	}

	if n >= minBiometricSamples && float64(totalFast)/float64(n-1) > 0.35 {
		return ErrBotBehavior
	}
	if sameKeyFast > maxSameKeyFastPairs {
		return ErrBotBehavior
	}

	// Robotic constant-interval check (e.g. setInterval / fixed sleep bot).
	if len(activeIKIs) >= minBiometricSamples {
		mean, stddev := meanStddev(activeIKIs)
		if stddev < minIKIStddevMs || (mean > 0 && stddev/mean < minIKICV) {
			return ErrBotBehavior
		}
	}

	// 4. Key hold duration (D) physics check: synthetic scripts often omit keyup (D=0) or use a constant D.
	if n >= minBiometricSamples {
		var holds []float64
		for _, ev := range events {
			if ev.D > 0 && ev.D < 2500 {
				holds = append(holds, float64(ev.D))
			}
		}
		if float64(len(holds))/float64(n) < minHoldValidRatio {
			return ErrBotBehavior
		}
		_, holdStd := meanStddev(holds)
		if holdStd < minHoldStddevMs {
			return ErrBotBehavior
		}
	}

	return nil
}

func meanStddev(xs []float64) (float64, float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	mean := sum / float64(len(xs))
	var sq float64
	for _, x := range xs {
		d := x - mean
		sq += d * d
	}
	return mean, math.Sqrt(sq / float64(len(xs)))
}

// passagePrefix returns the first n space-separated words of passage and its rune count.
func passagePrefix(passage string, n int) (string, int) {
	words := strings.Split(passage, " ")
	if n >= len(words) {
		return passage, utf8.RuneCountInString(passage)
	}
	sub := strings.Join(words[:n], " ")
	return sub, utf8.RuneCountInString(sub)
}

// passageSlice returns words[from:to] joined by spaces, along with whether the end of passage was reached.
func passageSlice(passage string, from, count int) (text string, newTotal int, done bool) {
	words := strings.Split(passage, " ")
	if from >= len(words) {
		return "", len(words), true
	}
	to := from + count
	if to >= len(words) {
		to = len(words)
		done = true
	}
	return strings.Join(words[from:to], " "), to, done
}
