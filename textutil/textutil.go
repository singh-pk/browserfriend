// Package textutil holds the small string helpers packages share: squashing and shortening text, and
// JSON encoding.
package textutil

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Squash collapses every run of white space in s to one space and trims the ends.
func Squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// Shorten cuts s to at most n runes at a word boundary, marking the cut with "…".
func Shorten(s string, n int) string {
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

// Marshal encodes v as JSON without HTML escaping (JSON.stringify does not escape <, > or &).
// indent "" gives compact output.
func Marshal(v any, indent string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}
