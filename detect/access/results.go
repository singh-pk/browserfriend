package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const results = "detect/results/access"

// save keeps s as the latest run of its set, and a line for it in history.jsonl.
func save(s summary) error {
	os.MkdirAll(results, 0o755)

	data, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(filepath.Join(results, name(s.Set, s.Mode)+".json"), append(data, '\n'), 0o644); err != nil {
		return err
	}

	entry := map[string]any{
		"set": s.Set, "mode": s.Mode, "network": s.Network, "when": s.When, "browser": s.Browser, "browserfriend": s.Version, "judge": s.Judge,
		"attempts": s.Attempts, "passed": s.Passed, "unresolved": s.Unresolved, "pass_pct": s.Rate, "upper_bound_pct": s.UpperBound,
	}

	if s.Plain != nil {
		entry["plain_pass_pct"], entry["browserfriend_pct_of_plain"] = s.Plain.Rate, s.Plain.OfReached
	}

	line, _ := json.Marshal(entry)

	file, err := os.OpenFile(filepath.Join(results, "history.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = file.Write(append(line, '\n'))

	return err
}

// writeTable puts the latest run of each set into docs/bot-detection.md, between its access markers: a
// summary of every set beside a plain Chrome's, then each challenge and real site.
func writeTable() error {
	const doc, start, end = "docs/bot-detection.md", "<!-- access:start -->", "<!-- access:end -->"

	var builder strings.Builder

	builder.WriteString(start + "\n")
	builder.WriteString(summaryTable())
	builder.WriteString(siteTable())
	builder.WriteString(end)

	text, err := os.ReadFile(doc)
	if err != nil {
		return err
	}

	startAt, endAt := strings.Index(string(text), start), strings.Index(string(text), end)
	if startAt < 0 || endAt < startAt {
		return fmt.Errorf("%s has no %s ... %s", doc, start, end)
	}

	return os.WriteFile(doc, []byte(string(text[:startAt])+builder.String()+string(text[endAt+len(end):])), 0o644)
}

// summaryTable has a row for each set that was run, clicking a checkbox before only looking, with a
// plain Chrome's attempts at the same moment beside browserfriend's when the run made them.
func summaryTable() string {
	sets := []struct{ file, name, short string }{
		{"challenges-agent", "Challenges and real sites", "the challenges and real sites"},
		{"challenges", "Challenges and real sites", "the challenges and real sites"},
		{"stealthbench-agent", "Stealth Bench V2, 100 hard sites", "Stealth Bench's sites"},
		{"stealthbench", "Stealth Bench V2, 100 hard sites", "Stealth Bench's sites"},
	}

	var table, notes strings.Builder

	judge, places := "", []string{}

	for _, set := range sets {
		s, ok := load(set.file)
		if !ok {
			continue
		}

		how := "only looking"
		if s.Mode == "agent" {
			how = "clicking a checkbox"
		}

		ours := fmt.Sprintf("%d\u00a0of\u00a0%d\u00a0(%.1f%%)", s.Passed, s.Attempts, s.Rate)
		if s.Mode == "agent" {
			ours = "**" + ours + "**"
		}

		if s.Unresolved > 0 {
			ours += fmt.Sprintf(", %d unresolved", s.Unresolved)
		}

		plain := "Not run"
		if s.Plain != nil {
			plain = fmt.Sprintf("%d\u00a0of\u00a0%d\u00a0(%.1f%%)", s.Plain.Passed, s.Attempts, s.Plain.Rate)
			notes.WriteString(plainLine(set.short, s))
		}

		fmt.Fprintf(&table, "| [%s × %d, %s](../%s/%s.json) | %s | %s |\n", set.name, s.Repetitions, how, results, set.file, ours, plain)

		if where := fmt.Sprintf("on %s from a %s network with Chrome %s", s.When[:10], s.Network, major(s.Browser)); !slices.Contains(places, where) {
			places = append(places, where)
		}

		if strings.HasPrefix(set.file, "stealthbench") {
			judge = s.Judge
		}
	}

	if table.Len() == 0 {
		return ""
	}

	text := "| Test | browserfriend | Plain Chrome |\n|---|---|---|\n" + table.String() +
		"\nThe runs were made " + strings.Join(places, ", and ") + ". Each test links to its results.\n" + notes.String()
	if judge != "" {
		text += fmt.Sprintf("\nStealth Bench's pages were judged by %s with the benchmark's own prompt, so these numbers aren't directly comparable with its published scores.\n", judge)
	}

	return text
}

// siteTable has a row for each challenge and real site: how browserfriend did clicking a checkbox and
// only looking, how a plain Chrome did, and every vendor the page showed.
func siteTable() string {
	looking, ok := load("challenges")
	if !ok {
		return ""
	}

	clicking, withClicks := load("challenges-agent")
	withPlain := looking.Plain != nil

	var builder strings.Builder

	fmt.Fprintf(&builder, "\n### Site by site\n\nEach challenge and real site, with %d attempts each. Clicking means clicking a checkbox, looking means only looking, and protection is what the page showed.\n\n", looking.Repetitions)

	header := []string{"Site", "What it tests"}
	if withClicks {
		header = append(header, "Clicking")
	}

	header = append(header, "Looking")
	if withPlain {
		header = append(header, "Plain Chrome")
	}

	header = append(header, "Protection")
	builder.WriteString("| " + strings.Join(header, " | ") + " |\n|" + strings.Repeat("---|", len(header)) + "\n")

	looks, clicks := bySite(looking.Results), bySite(clicking.Results)

	// In the order of the challenges list, which groups the checks before the real sites.
	order := slices.Collect(maps.Keys(looks))
	slices.Sort(order)
	slices.SortStableFunc(order, func(a, b string) int { return position(a) - position(b) })

	for _, site := range order {
		attempts := looks[site]
		last, vendors := attempts[len(attempts)-1], []string{}

		for _, r := range attempts {
			vendors = merge(vendors, r.Vendors)
		}

		for _, r := range clicks[site] {
			vendors = merge(vendors, r.Vendors)
		}

		seen := strings.Join(vendors, ", ")
		if seen == "" {
			seen = "none seen"
		}

		row := []string{fmt.Sprintf("[%s](%s)", site, last.URL), last.Tests}
		if withClicks {
			row = append(row, tally(clicks[site], false))
		}

		row = append(row, tally(attempts, false))
		if withPlain {
			row = append(row, tally(attempts, true))
		}

		row = append(row, seen)
		builder.WriteString("| " + strings.Join(row, " | ") + " |\n")
	}

	return builder.String()
}

// bySite groups attempts by their task.
func bySite(attempts []attempt) map[string][]attempt {
	sites := map[string][]attempt{}
	for _, r := range attempts {
		sites[r.Task] = append(sites[r.Task], r)
	}

	return sites
}

// tally is how many of attempts got through, for browserfriend or, with plain, for the plain Chrome
// beside it, marked.
func tally(attempts []attempt, plain bool) string {
	if len(attempts) == 0 {
		return "Not run"
	}

	outcome := func(r attempt) string {
		if plain {
			return r.Plain
		}

		return r.Outcome
	}

	through := 0

	for _, r := range attempts {
		if passed(outcome(r)) {
			through++
		}
	}

	last := attempts[len(attempts)-1]

	return fmt.Sprintf("%s\u00a0%d\u00a0of\u00a0%d", mark(mixed(outcome(last), through, len(attempts))), through, len(attempts))
}

// load reads the latest run kept under file (a set, and -agent for agent mode).
func load(file string) (summary, bool) {
	var s summary

	data, err := os.ReadFile(filepath.Join(results, file+".json"))
	if err != nil || json.Unmarshal(data, &s) != nil {
		return s, false
	}

	if s.Mode == "" { // kept before there were modes: Stealth Bench's protocol
		s.Mode = "watch"
	}

	return s, true
}

// plainLine says how browserfriend did where a plain Chrome got through, and on how many attempts only
// one of them did.
func plainLine(sites string, s summary) string {
	how := "Only looking at"
	if s.Mode == "agent" {
		how = "Clicking a checkbox on"
	}

	text := fmt.Sprintf("\n%s %s, browserfriend", how, sites)
	if s.Plain.Passed > 0 {
		text += fmt.Sprintf(" got through on %.1f%% of the attempts a plain Chrome got through on, and it", s.Plain.OfReached)
	}

	return text + fmt.Sprintf(" alone got through on %d. A plain Chrome alone got through on %d.\n", s.Plain.OnlyBF, s.Plain.OnlyPlain)
}

// mixed is outcome, or mixed when some but not all of the attempts got through.
func mixed(outcome string, through, attempts int) string {
	if through > 0 && through < attempts {
		return "mixed"
	}

	return outcome
}

// position is a task's place in the challenges list (after it, when it isn't there).
func position(id string) int {
	for i, t := range challenges {
		if t.ID == id {
			return i
		}
	}

	return len(challenges)
}

func mark(outcome string) string {
	switch outcome {
	case "pass", "accessible":
		return "🟢"
	case "fail", "bot_block":
		return "🔴"
	case "mixed":
		return "🟡"
	default:
		return "⚪"
	}
}

func major(version string) string {
	m, _, _ := strings.Cut(version, ".")
	return m
}
