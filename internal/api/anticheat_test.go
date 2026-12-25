package api

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
)

// simulateHuman generates a realistic keystroke stream for typing text over ~durationMs.
func simulateHuman(text string, avgIntervalMs float64, seed uint64) []KeyEvent {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b9))
	runes := []rune(text)
	events := make([]KeyEvent, 0, len(runes))
	var t int64
	for i, r := range runes {
		if i > 0 {
			// Log-normal-like spread around avgIntervalMs (CV ~ 0.35), with slightly longer pauses at spaces.
			factor := 0.55 + rng.Float64()*0.95
			if r == ' ' {
				factor *= 1.25
			}
			step := int64(avgIntervalMs * factor)
			if step < 25 {
				step = 25
			}
			t += step
		}
		hold := 40 + int64(rng.IntN(75)) // 40..114ms natural hold duration
		events = append(events, KeyEvent{
			T:  t,
			D:  hold,
			K:  string(r),
			C:  "KeyX",
			Tr: true,
		})
	}
	return events
}

func TestReplayAndVerify_HumanTypingPasses(t *testing.T) {
	passage := strings.Repeat("çiçek güneş ışık masa kalem defter kitap rüzgar deniz orman ", 20)
	passage = strings.TrimSpace(passage)

	t.Run("normal 60 WPM human", func(t *testing.T) {
		target := strings.Join(strings.Split(passage, " ")[:55], " ")
		events := simulateHuman(target, 165, 1)
		res, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if err != nil {
			t.Fatalf("expected human typing to pass, got %v", err)
		}
		if res.Score != 55 {
			t.Fatalf("score = %d, want 55", res.Score)
		}
		if res.Accuracy != 100 {
			t.Fatalf("accuracy = %v, want 100", res.Accuracy)
		}
	})

	t.Run("fast 150 WPM human with backspaces and typos", func(t *testing.T) {
		target := strings.Join(strings.Split(passage, " ")[:120], " ")
		events := simulateHuman(target, 65, 42)
		// Inject a typo + backspace near index 20.
		if len(events) > 25 {
			tAt := events[20].T
			bad := KeyEvent{T: tAt, D: 55, K: "x", C: "KeyX", Tr: true}
			bs := KeyEvent{T: tAt + 80, D: 62, K: "Backspace", C: "Backspace", Tr: true}
			for i := 20; i < len(events); i++ {
				events[i].T += 160
			}
			events = append(events[:20], append([]KeyEvent{bad, bs}, events[20:]...)...)
		}
		res, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if err != nil {
			t.Fatalf("expected fast human with backspace to pass, got %v", err)
		}
		if res.Score != 120 {
			t.Fatalf("score = %d, want 120", res.Score)
		}
		if res.Accuracy >= 100 {
			t.Fatalf("expected accuracy < 100 after typo, got %v", res.Accuracy)
		}
	})

	t.Run("stop mode ignores wrong keys without advancing", func(t *testing.T) {
		short := "ev su kedi"
		events := []KeyEvent{
			{T: 0, D: 60, K: "e", C: "KeyE", Tr: true},
			{T: 120, D: 55, K: "x", C: "KeyX", Tr: true}, // wrong key in stop mode
			{T: 260, D: 70, K: "v", C: "KeyV", Tr: true},
			{T: 410, D: 48, K: " ", C: "Space", Tr: true},
			{T: 580, D: 63, K: "s", C: "KeyS", Tr: true},
			{T: 710, D: 52, K: "u", C: "KeyU", Tr: true},
		}
		res, err := ReplayAndVerify(short, len([]rune(short)), nil, "stop", events)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if res.Score != 2 {
			t.Fatalf("score = %d, want 2", res.Score)
		}
		if res.Keystrokes != 6 || res.CorrectKeystrokes != 5 {
			t.Fatalf("keystrokes = %d/%d, want 5/6", res.CorrectKeystrokes, res.Keystrokes)
		}
	})
}

func TestReplayAndVerify_BlocksAttacks(t *testing.T) {
	passage := strings.Repeat("alpha bravo charlie delta echo foxtrot golf hotel india juliet ", 15)
	passage = strings.TrimSpace(passage)
	target := strings.Join(strings.Split(passage, " ")[:40], " ")

	t.Run("untrusted synthetic KeyboardEvent", func(t *testing.T) {
		events := simulateHuman(target, 120, 7)
		events[5].Tr = false
		_, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if !errors.Is(err, ErrUntrustedInput) {
			t.Fatalf("got %v, want ErrUntrustedInput", err)
		}
	})

	t.Run("constant-interval setInterval bot", func(t *testing.T) {
		runes := []rune(target)
		events := make([]KeyEvent, len(runes))
		for i, r := range runes {
			events[i] = KeyEvent{T: int64(i) * 80, D: 40 + int64(i%20), K: string(r), C: "KeyA", Tr: true}
		}
		_, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if !errors.Is(err, ErrBotBehavior) {
			t.Fatalf("got %v, want ErrBotBehavior", err)
		}
	})

	t.Run("instant paste / 1ms burst", func(t *testing.T) {
		runes := []rune(target)
		events := make([]KeyEvent, len(runes))
		for i, r := range runes {
			events[i] = KeyEvent{T: int64(i) * 2, D: 50 + int64(i%15), K: string(r), C: "KeyA", Tr: true}
		}
		_, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if !errors.Is(err, ErrBotBehavior) {
			t.Fatalf("got %v, want ErrBotBehavior", err)
		}
	})

	t.Run("missing keyup hold durations (D=0)", func(t *testing.T) {
		events := simulateHuman(target, 120, 9)
		for i := range events {
			events[i].D = 0
		}
		_, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if !errors.Is(err, ErrBotBehavior) {
			t.Fatalf("got %v, want ErrBotBehavior", err)
		}
	})

	t.Run("constant hold duration (D=50 for all)", func(t *testing.T) {
		events := simulateHuman(target, 120, 11)
		for i := range events {
			events[i].D = 50
		}
		_, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if !errors.Is(err, ErrBotBehavior) {
			t.Fatalf("got %v, want ErrBotBehavior", err)
		}
	})

	t.Run("typing beyond revealed chunk", func(t *testing.T) {
		events := simulateHuman(target, 120, 13)
		_, err := ReplayAndVerify(passage, 50, nil, "continue", events)
		if !errors.Is(err, ErrChunkViolation) {
			t.Fatalf("got %v, want ErrChunkViolation", err)
		}
	})

	t.Run("typing chunk before server delivered it", func(t *testing.T) {
		events := simulateHuman(target, 120, 15)
		chunks := []chunkRecord{
			{Words: 10, Chars: 0, AtMs: 0},
			{Words: 40, Chars: 60, AtMs: 45_000}, // server delivered char 60 at 45s, but fake log typed it at ~7s
		}
		_, err := ReplayAndVerify(passage, len([]rune(passage)), chunks, "continue", events)
		if !errors.Is(err, ErrChunkViolation) {
			t.Fatalf("got %v, want ErrChunkViolation", err)
		}
	})

	t.Run("dumping 40 words in 8 seconds then waiting", func(t *testing.T) {
		events := simulateHuman(target, 28, 17)
		_, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if !errors.Is(err, ErrBotBehavior) {
			t.Fatalf("got %v, want ErrBotBehavior", err)
		}
	})

	t.Run("non-monotonic timestamps", func(t *testing.T) {
		events := simulateHuman(target, 120, 19)
		events[10].T = events[9].T - 5
		_, err := ReplayAndVerify(passage, len([]rune(passage)), nil, "continue", events)
		if !errors.Is(err, ErrInvalidTelemetry) {
			t.Fatalf("got %v, want ErrInvalidTelemetry", err)
		}
	})
}
