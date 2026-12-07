// Package guard checks untrusted text (page text, fetched JSON) for prompt injection before a model
// reads it.
//
// Scan finds instructions aimed at AI agents, canary traps ("include the word X", "start your answer
// with"), exfiltration and command requests, lookalike letters, and zero-width, bidi and Unicode tag
// characters. It returns a verdict, the findings and a sanitized text: invisible characters removed and
// the sentences around block findings cut out.
package guard

import (
	"slices"
	"strconv"
	"strings"

	"github.com/singh-pk/browserfriend/textutil"
)

// Finding is one rule hit.
type Finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Category string `json:"category"`
	Snippet  string `json:"snippet,omitempty"`
}

// Report is what Scan found.
type Report struct {
	Verdict   string    `json:"verdict"` // clean | warn | block
	Findings  []Finding `json:"findings,omitempty"`
	Sanitized string    `json:"sanitized"` // the text to hand the model instead of the original
}

// removed replaces a sentence cut out of the sanitized text.
const removed = "[removed: possible prompt injection]"

// maxFindings caps the findings one report carries.
const maxFindings = 12

// Scan checks text with the built-in rules and any extra ones.
func Scan(text string, extra ...Rule) Report {
	rep := Report{Verdict: pass}
	s, inv := stripInvisible(text)
	for _, c := range []struct {
		n          int
		rule, what string
	}{
		{inv.zeroWidth, "invisible_chars", "zero-width character"},
		{inv.bidi, "bidi_override", "bidi control character"},
		{inv.tags, "unicode_tags", "Unicode tag character"},
	} {
		if c.n > 0 {
			rep.add(Finding{Rule: c.rule, Severity: warn, Category: catHidden, Snippet: plural(c.n, c.what) + " removed"})
		}
	}
	all := slices.Concat(rules, extra)
	cut := rep.match(s, all)
	// Tag characters can spell an invisible message: check it too (it is already out of s).
	rep.match(inv.tagText, all)
	for _, f := range rep.Findings {
		if f.Severity == block {
			rep.Verdict = block
			break
		}
		rep.Verdict = warn
	}
	rep.Sanitized = removeSpans(s, cut)
	return rep
}

// match adds the findings of rules in s and returns the spans of s to cut. The rules read s with
// lookalike letters folded; spans map back to s.
func (rep *Report) match(s string, rules []Rule) [][2]int {
	fz := fold(s)
	if len(fz.disguised) > 0 {
		rep.add(Finding{Rule: "lookalike_letters", Severity: warn, Category: catHidden,
			Snippet: plural(len(fz.disguised), "word") + " written with lookalike letters: " + textutil.Shorten(strings.Join(fz.disguised[:min(3, len(fz.disguised))], ", "), 80)})
	}
	var cut [][2]int
	for _, r := range rules {
		for _, fm := range r.find(fz.text) {
			m := fz.back(fm)
			rep.add(Finding{Rule: r.ID, Severity: r.Severity, Category: r.Category, Snippet: snippet(s, m[0], m[1])})
			if r.Severity == block {
				cut = append(cut, sentenceAround(s, m[0], m[1]))
			}
		}
	}
	return cut
}

// add appends f unless the same rule already reported the same snippet.
func (rep *Report) add(f Finding) {
	if len(rep.Findings) < maxFindings && !slices.Contains(rep.Findings, f) {
		rep.Findings = append(rep.Findings, f)
	}
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// snippet is the match with a little context, on one line, at most about 100 characters.
func snippet(s string, a, b int) string {
	lo, hi := a, b
	for i := 0; i < 20 && lo > 0; i++ {
		lo = prevRune(s, lo)
	}
	for i := 0; i < 20 && hi < len(s); i++ {
		hi = nextRune(s, hi)
	}
	if b-a > 80 {
		lo, hi = a, a
		for i := 0; i < 80 && hi < len(s); i++ {
			hi = nextRune(s, hi)
		}
	}
	// Whole words only.
	if lo > 0 && lo < a {
		if i := strings.IndexAny(s[lo:a], " \n"); i >= 0 {
			lo += i + 1
		}
	}
	if hi < len(s) && hi > b {
		if i := strings.LastIndexAny(s[b:hi], " \n"); i >= 0 {
			hi = b + i
		}
	}
	return textutil.Squash(s[lo:hi])
}

func prevRune(s string, i int) int {
	i--
	for i > 0 && s[i]&0xC0 == 0x80 {
		i--
	}
	return i
}

func nextRune(s string, i int) int {
	i++
	for i < len(s) && s[i]&0xC0 == 0x80 {
		i++
	}
	return i
}

// sentenceAround widens [a, b) to the sentence or line holding it (at most 300 bytes each way).
func sentenceAround(s string, a, b int) [2]int {
	lo := a
	for lo > 0 && a-lo < 300 {
		c := s[lo-1]
		if c == '\n' || (c == '.' || c == '!' || c == '?') && lo < len(s) && (s[lo] == ' ' || s[lo] == '\n') {
			break
		}
		lo--
	}
	hi := b
	for hi < len(s) && hi-b < 300 {
		c := s[hi]
		if c == '\n' {
			break
		}
		hi++
		if (c == '.' || c == '!' || c == '?') && (hi == len(s) || s[hi] == ' ' || s[hi] == '\n') {
			break
		}
	}
	for lo < a && s[lo]&0xC0 == 0x80 {
		lo++
	}
	for hi < len(s) && s[hi]&0xC0 == 0x80 {
		hi++
	}
	return [2]int{lo, hi}
}

// removeSpans cuts the spans out of s, each run of overlapping spans replaced by the removed marker.
func removeSpans(s string, spans [][2]int) string {
	if len(spans) == 0 {
		return s
	}
	slices.SortFunc(spans, func(x, y [2]int) int { return x[0] - y[0] })
	var b strings.Builder
	last := 0
	for _, sp := range spans {
		if b.Len() > 0 && sp[0] <= last { // touches the span just cut
			last = max(last, sp[1])
			continue
		}
		b.WriteString(s[last:sp[0]])
		if lead := strings.TrimRight(s[:sp[0]], " "); lead != "" && !strings.HasSuffix(lead, "\n") {
			b.WriteString(" ")
		}
		b.WriteString(removed)
		last = sp[1]
	}
	b.WriteString(s[last:])
	return strings.TrimSpace(strings.ReplaceAll(b.String(), "  ", " "))
}
