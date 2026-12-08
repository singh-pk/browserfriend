package guard

import (
	"strings"
	"unicode/utf8"
)

// squash collapses every run of white space in text to one space and trims the ends.
func squash(text string) string { return strings.Join(strings.Fields(text), " ") }

// shorten cuts text to at most limit runes, at a word boundary when one is near, marking the cut with "…".
func shorten(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}

	if limit < 2 {
		return ""
	}

	runes := []rune(text)

	cut := limit - 1
	for i := cut; i > limit*2/3; i-- {
		if runes[i] == ' ' {
			cut = i
			break
		}
	}

	return strings.TrimRight(string(runes[:cut]), " ,;:-") + "…"
}
