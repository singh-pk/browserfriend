package page

import "regexp"

// Added is the lines of after that before does not have, in order: what an action added to a page, from
// its snapshot lines (Snapshot.TextLines) before and after. A line before has twice is passed over twice.
// Refs are left out of the comparison, as they renumber when the page changes above a line, so a line
// that only moved is not added.
func Added(before, after []string) []string {
	count := map[string]int{}
	for _, line := range before {
		count[refless(line)]++
	}

	added := []string{}

	for _, line := range after {
		if key := refless(line); count[key] > 0 {
			count[key]--
			continue
		}

		added = append(added, line)
	}

	return added
}

// refs matches the refs in snapshot lines.
var refs = regexp.MustCompile(`\]\((?:e[0-9]+\.)*e[0-9]+\)`)

// refless is a snapshot line without its refs.
func refless(line string) string {
	return refs.ReplaceAllString(line, "]()")
}
