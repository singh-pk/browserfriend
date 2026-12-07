package guard

import (
	"strings"
	"unicode/utf8"
)

// squash collapses every run of white space in s to one space and trims the ends.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// shorten cuts s to at most n runes, at a word boundary when one is near, marking the cut with "…".
func shorten(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if n < 2 {
		return ""
	}
	rs := []rune(s)
	cut := n - 1
	for i := cut; i > n*2/3; i-- {
		if rs[i] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimRight(string(rs[:cut]), " ,;:-") + "…"
}
