package api

import "testing"

func TestCorrectWords(t *testing.T) {
	tests := []struct {
		name    string
		passage string
		typed   string
		want    int
	}{
		{"all correct", "ev su kedi", "ev su kedi", 3},
		{"one typo", "ev su kedi", "ev sx kedi", 2},
		{"ignores incomplete word", "ev su kedi", "ev su ked", 2},
		{"empty typed", "ev su kedi", "", 0},
		{"missed space shifts nothing", "ev su", "evxsu", 2},
		{"turkish utf8 runes", "çiçek güneş ışık", "çiçek güneş ışı", 2},
		{"turkish utf8 full", "çiçek güneş ışık", "çiçek güneş ışık", 3},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CorrectWords(tc.passage, tc.typed); got != tc.want {
				t.Fatalf("CorrectWords(%q, %q) = %d, want %d", tc.passage, tc.typed, got, tc.want)
			}
		})
	}
}
