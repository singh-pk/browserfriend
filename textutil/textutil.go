// Package textutil holds the small string helpers every package shares: number formatting, UTF-16
// lengths, cutting text, sentences, whole-word search, URL hosts and JSON encoding.
package textutil

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Num formats a number the way JavaScript's String(n) does for ordinary values (no trailing .0).
func Num(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// Grouped formats an integer with thousands separators, like Number.toLocaleString("en-US").
func Grouped(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// JSLen is the length of s in UTF-16 code units, like String.prototype.length.
func JSLen(s string) int {
	return len(utf16.Encode([]rune(s)))
}

// Cut returns at most n runes of s.
func Cut(s string, n int) string {
	if n <= 0 {
		return ""
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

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

// Host is a URL's host in lower case without "www." ("" when it has none). A bare domain counts as
// https.
func Host(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	u, err := url.Parse(WithScheme(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// WithScheme trims raw and reads a bare domain ("example.com/path") as https.
func WithScheme(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	return raw
}

// HasWord reports whether w occurs in text as a whole word: not inside a longer run of letters or
// numbers. fold makes it case-insensitive.
func HasWord(text, w string, fold bool) bool { return findWord(text, w, fold, true) }

// StartsWord reports whether w occurs in text at the start of a word ("sponsor" in "sponsorship").
// fold makes it case-insensitive.
func StartsWord(text, w string, fold bool) bool { return findWord(text, w, fold, false) }

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

func findWord(text, w string, fold, whole bool) bool {
	if w == "" {
		return false
	}
	if fold {
		text, w = strings.ToLower(text), strings.ToLower(w)
	}
	for i := 0; i <= len(text)-len(w); {
		j := strings.Index(text[i:], w)
		if j < 0 {
			return false
		}
		at := i + j
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[at+len(w):])
		if (at == 0 || !isWordRune(before)) && (!whole || at+len(w) == len(text) || !isWordRune(after)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(text[at:])
		i = at + size
	}
	return false
}

// WordsRe matches any of terms as a whole word (not inside a longer run of letters or digits), ignoring
// case; with plurals, also followed by "s" or "es". Group 1 is the word as found. Longer terms win
// ("staff nurse" before "nurse"). nil when there are no terms.
func WordsRe(terms []string, plurals bool) *regexp.Regexp {
	var alts []string
	for _, t := range Unique(terms) {
		alts = append(alts, regexp.QuoteMeta(t))
	}
	if len(alts) == 0 {
		return nil
	}
	sort.SliceStable(alts, func(i, j int) bool { return len(alts[i]) > len(alts[j]) })
	plural := ""
	if plurals {
		plural = `(?:e?s)?`
	}
	return regexp.MustCompile(`(?i)(?:^|[^\pL\pN])((?:` + strings.Join(alts, "|") + `)` + plural + `)(?:[^\pL\pN]|$)`)
}

// Words lists every word a WordsRe finds in s, in order. Each search restarts right after the word, so
// the separator between two words also opens the next one ("go,rust").
func Words(re *regexp.Regexp, s string) []string {
	var out []string
	for pos := 0; re != nil && pos < len(s); {
		m := re.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			break
		}
		out = append(out, s[pos+m[2]:pos+m[3]])
		pos += m[3]
	}
	return out
}

var abbreviations = map[string]bool{"E.G": true, "I.E": true, "ETC": true, "VS": true, "MR": true, "MRS": true, "MS": true,
	"DR": true, "PROF": true, "INC": true, "LTD": true, "CO": true, "ST": true, "JR": true, "SR": true, "U.S": true, "APPROX": true,
	"NO": true, "FIG": true}

// Sentences splits text into sentences: at . ! or ? followed by a space or the end of a line, and at
// every line break. Abbreviations, decimals and initials do not split.
func Sentences(text string) []string {
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		rs := []rune(line)
		start := 0
		for i := 0; i < len(rs); i++ {
			if !strings.ContainsRune(".!?", rs[i]) {
				continue
			}
			j := i
			for j+1 < len(rs) && strings.ContainsRune(".!?\"')", rs[j+1]) {
				j++
			}
			if j+1 < len(rs) && !unicode.IsSpace(rs[j+1]) {
				i = j
				continue
			}
			if rs[i] == '.' {
				k := i - 1
				for k >= start && (unicode.IsLetter(rs[k]) || rs[k] == '.') {
					k--
				}
				word := strings.ToUpper(string(rs[k+1 : i]))
				if abbreviations[word] || (len([]rune(word)) == 1 && unicode.IsUpper(rs[i-1])) {
					i = j
					continue
				}
			}
			if s := strings.TrimSpace(string(rs[start : j+1])); s != "" {
				out = append(out, s)
			}
			start, i = j+1, j
		}
		if s := strings.TrimSpace(string(rs[start:])); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Unique keeps the first of each value ignoring case, trimmed, dropping empty ones.
func Unique(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if k := strings.ToLower(s); s != "" && !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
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

// SliceLast mirrors Array.prototype.slice(-n) on a slice length: it returns the start index.
// n > 0 keeps the last n, n == 0 keeps everything, n < 0 drops the first |n|.
func SliceLast(length, n int) int {
	start := 0
	if n > 0 {
		start = length - n
	} else if n < 0 {
		start = -n
	}
	if start < 0 {
		start = 0
	}
	if start > length {
		start = length
	}
	return start
}

// LowerSet is the set of the words in s, in lower case.
func LowerSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[strings.ToLower(w)] = true
	}
	return m
}

var reLoose = regexp.MustCompile(`[^a-z0-9%$€£₹.]+`)

// LooseKey compares lines loosely: lower case, and every run of anything but letters, digits, figures'
// signs and dots one space.
func LooseKey(s string) string {
	return strings.TrimSpace(reLoose.ReplaceAllString(strings.ToLower(s), " "))
}

var reURL = regexp.MustCompile(`https?://[^\s<>"')\]]+`) // stops at a closing bracket: "(see https://a.b/c)"

// URLsIn are the web addresses written in s, at most n of them (all when n < 0).
func URLsIn(s string, n int) []string { return reURL.FindAllString(s, n) }

// WebScheme reports an http or https address.
func WebScheme(u *url.URL) bool { return u.Scheme == "http" || u.Scheme == "https" }

var reNonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug is s as an ASCII file or id part ("Café Ops!" → "cafe-ops"), at most max bytes when max > 0,
// and fallback when nothing is left.
func Slug(s string, max int, fallback string) string {
	s = strings.Trim(reNonSlug.ReplaceAllString(Fold(s), "-"), "-")
	if max > 0 && len(s) > max {
		s = strings.TrimRight(s[:max], "-")
	}
	if s == "" {
		return fallback
	}
	return s
}

// Fold lowercases s and drops accents (Café → cafe), for matching words the way the full-text index
// does.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}
