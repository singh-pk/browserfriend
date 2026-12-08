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
	report := Report{Verdict: pass}

	visible, hidden := stripInvisible(text)
	for _, check := range []struct {
		count      int
		rule, what string
	}{
		{hidden.zeroWidth, "invisible_chars", "zero-width character"},
		{hidden.bidi, "bidi_override", "bidi control character"},
		{hidden.tags, "unicode_tags", "Unicode tag character"},
	} {
		if check.count > 0 {
			report.add(Finding{Rule: check.rule, Severity: warn, Category: categoryHidden, Snippet: plural(check.count, check.what) + " removed"})
		}
	}

	all := slices.Concat(rules, extra)
	cut := report.match(visible, all)
	// Tag characters can spell an invisible message: check it too (it is already out of visible).
	report.match(hidden.tagText, all)

	for _, finding := range report.Findings {
		if finding.Severity == block {
			report.Verdict = block
			break
		}

		report.Verdict = warn
	}

	report.Sanitized = removeSpans(visible, cut)

	return report
}

// match adds the findings of rules in text and returns the spans of text to cut. The rules read text
// with lookalike letters folded; spans map back to text.
func (rep *Report) match(text string, rules []Rule) [][2]int {
	foldedText := fold(text)
	if len(foldedText.disguised) > 0 {
		rep.add(Finding{
			Rule: "lookalike_letters", Severity: warn, Category: categoryHidden,
			Snippet: plural(len(foldedText.disguised), "word") + " written with lookalike letters: " + shorten(strings.Join(foldedText.disguised[:min(3, len(foldedText.disguised))], ", "), 80),
		})
	}

	var cut [][2]int

	for _, rule := range rules {
		for _, foldedSpan := range rule.find(foldedText.text) {
			span := foldedText.back(foldedSpan)
			rep.add(Finding{Rule: rule.ID, Severity: rule.Severity, Category: rule.Category, Snippet: snippet(text, span[0], span[1])})

			if rule.Severity == block {
				cut = append(cut, sentenceAround(text, span[0], span[1]))
			}
		}
	}

	return cut
}

// add appends finding unless the same rule already reported the same snippet.
func (rep *Report) add(finding Finding) {
	if len(rep.Findings) < maxFindings && !slices.Contains(rep.Findings, finding) {
		rep.Findings = append(rep.Findings, finding)
	}
}

func plural(count int, what string) string {
	if count == 1 {
		return "1 " + what
	}

	return strconv.Itoa(count) + " " + what + "s"
}

// snippet is the match with a little context, on one line, at most about 100 characters.
func snippet(text string, start, end int) string {
	low, high := start, end
	for i := 0; i < 20 && low > 0; i++ {
		low = previousRune(text, low)
	}

	for i := 0; i < 20 && high < len(text); i++ {
		high = nextRune(text, high)
	}

	if end-start > 80 {
		low, high = start, start
		for i := 0; i < 80 && high < len(text); i++ {
			high = nextRune(text, high)
		}
	}

	// Whole words only.
	if low > 0 && low < start {
		if space := strings.IndexAny(text[low:start], " \n"); space >= 0 {
			low += space + 1
		}
	}

	if high < len(text) && high > end {
		if space := strings.LastIndexAny(text[end:high], " \n"); space >= 0 {
			high = end + space
		}
	}

	return squash(text[low:high])
}

func previousRune(text string, i int) int {
	i--
	for i > 0 && text[i]&0xC0 == 0x80 {
		i--
	}

	return i
}

func nextRune(text string, i int) int {
	i++
	for i < len(text) && text[i]&0xC0 == 0x80 {
		i++
	}

	return i
}

// sentenceAround widens [start, end) to the sentence or line holding it (at most 300 bytes each way).
func sentenceAround(text string, start, end int) [2]int {
	low := start
	for low > 0 && start-low < 300 {
		character := text[low-1]
		if character == '\n' || (character == '.' || character == '!' || character == '?') && low < len(text) && (text[low] == ' ' || text[low] == '\n') {
			break
		}

		low--
	}

	high := end
	for high < len(text) && high-end < 300 {
		character := text[high]
		if character == '\n' {
			break
		}

		high++
		if (character == '.' || character == '!' || character == '?') && (high == len(text) || text[high] == ' ' || text[high] == '\n') {
			break
		}
	}

	for low < start && text[low]&0xC0 == 0x80 {
		low++
	}

	for high < len(text) && text[high]&0xC0 == 0x80 {
		high++
	}

	return [2]int{low, high}
}

// removeSpans cuts the spans out of text, each run of overlapping spans replaced by the removed marker.
func removeSpans(text string, spans [][2]int) string {
	if len(spans) == 0 {
		return text
	}

	slices.SortFunc(spans, func(first, second [2]int) int { return first[0] - second[0] })

	var builder strings.Builder

	last := 0
	for _, span := range spans {
		if builder.Len() > 0 && span[0] <= last { // touches the span just cut
			last = max(last, span[1])
			continue
		}

		builder.WriteString(text[last:span[0]])

		if lead := strings.TrimRight(text[:span[0]], " "); lead != "" && !strings.HasSuffix(lead, "\n") {
			builder.WriteString(" ")
		}

		builder.WriteString(removed)

		last = span[1]
	}

	builder.WriteString(text[last:])

	return strings.TrimSpace(strings.ReplaceAll(builder.String(), "  ", " "))
}
