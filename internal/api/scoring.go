package api

import "strings"

// CorrectWords implements the exact same scoring rule as daktilab/src/engine/metrics.ts:
// a word counts once its last character is typed and every character at those positions matches.
// Compares by Unicode rune positions so multi-byte Turkish letters match JS/Java semantics.
func CorrectWords(passage, typed string) int {
	typedRunes := []rune(typed)
	score := 0
	off := 0
	for word := range strings.SplitSeq(passage, " ") {
		wordRunes := []rune(word)
		if len(typedRunes) < off+len(wordRunes) {
			break
		}
		ok := true
		for i, r := range wordRunes {
			if typedRunes[off+i] != r {
				ok = false
				break
			}
		}
		if ok {
			score++
		}
		off += len(wordRunes) + 1
	}
	return score
}
