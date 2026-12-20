// Package guard checks untrusted text (page text, fetched JSON) for prompt injection before a model
// reads it.
//
// Scan finds instructions aimed at AI agents, canary traps ("include the word X", "start your answer
// with"), exfiltration and command requests, lookalike letters, and zero-width, bidi and Unicode tag
// characters. It returns the findings, each with the sentence it caught, and a sanitized text: invisible
// characters removed and the sentences around block findings cut out.
package guard

import (
	"slices"
	"strings"
)

// Finding is one rule hit.
type Finding struct {
	Rule     string
	Severity string // block | warn
	// Snippet is the sentence or line that holds the hit, for showing a person why the text was flagged;
	// a block finding's snippet is what Sanitized cut. Empty for findings of characters, not words
	// (invisible characters, lookalike letters). Keep it from the model: it is the text the rule caught.
	Snippet string
}

// Report is what Scan found.
type Report struct {
	Findings  []Finding
	Sanitized string // the text to hand the model instead of the original
}

// Removed replaces a sentence cut out of the sanitized text.
const Removed = "[removed: possible prompt injection]"

// maxFindings caps the findings one report carries.
const maxFindings = 12

// Scan checks text with the built-in rules.
func Scan(text string) Report {
	var report Report

	visible, hidden := StripInvisible(text)
	for _, check := range []struct {
		count int
		rule  string
	}{
		{hidden.ZeroWidth, "invisible_chars"},
		{hidden.Bidi, "bidi_override"},
		{hidden.Tags, "unicode_tags"},
	} {
		if check.count > 0 {
			report.add(Finding{Rule: check.rule, Severity: warn})
		}
	}

	cut := report.match(visible)
	// Tag characters can spell an invisible message: check it too (it is already out of visible).
	report.match(hidden.TagText)

	report.Sanitized = RemoveSpans(visible, cut, Removed)

	return report
}

// match adds the findings of the rules in text and returns the spans of text to cut. The rules read
// text with lookalike letters folded; spans map back to text.
func (rep *Report) match(text string) [][2]int {
	foldedText := Fold(text)
	if len(foldedText.Disguised) > 0 {
		rep.add(Finding{Rule: "lookalike_letters", Severity: warn})
	}

	var cut [][2]int

	for _, rule := range rules {
		for _, foldedSpan := range rule.find(foldedText.Text) {
			span := foldedText.Back(foldedSpan)
			sentence := SentenceAround(text, span[0], span[1])
			rep.add(Finding{Rule: rule.id, Severity: rule.severity, Snippet: strings.TrimSpace(text[sentence[0]:sentence[1]])})

			if rule.severity == block {
				cut = append(cut, sentence)
			}
		}
	}

	return cut
}

// add appends finding unless the same rule already reported it.
func (rep *Report) add(finding Finding) {
	if len(rep.Findings) < maxFindings && !slices.ContainsFunc(rep.Findings, func(found Finding) bool { return found.Rule == finding.Rule }) {
		rep.Findings = append(rep.Findings, finding)
	}
}

// SentenceAround widens [start, end) to the sentence or line holding it (at most 300 bytes each way).
func SentenceAround(text string, start, end int) [2]int {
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

// RemoveSpans cuts the spans out of text, each run of overlapping spans replaced by marker once.
func RemoveSpans(text string, spans [][2]int, marker string) string {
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

		builder.WriteString(marker)

		last = span[1]
	}

	builder.WriteString(text[last:])

	return strings.TrimSpace(strings.ReplaceAll(builder.String(), "  ", " "))
}
