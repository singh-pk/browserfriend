package main

import (
	"encoding/json"
	"fmt"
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

// writeTable puts the latest run of each set into docs/bot-detection.md, between its access markers.
func writeTable() error {
	const doc, start, end = "docs/bot-detection.md", "<!-- access:start -->", "<!-- access:end -->"

	var builder strings.Builder

	builder.WriteString(start + "\n")

	if s, ok := load("challenges"); ok {
		fmt.Fprintf(&builder, "Challenges and real sites, %s from a %s network, Chrome %s, %d attempt(s) each ([results](../%s/challenges.json)):\n\n",
			s.When[:10], s.Network, major(s.Browser), s.Repetitions, results)
		withPlain := s.Plain != nil

		if withPlain {
			builder.WriteString("| Site | What it tests | Got through | Plain Chrome | Protection seen |\n|---|---|---|---|---|\n")
		} else {
			builder.WriteString("| Site | What it tests | Got through | Protection seen |\n|---|---|---|---|\n")
		}

		// One row per site: how many of its attempts passed, the detail of the last, every vendor seen.
		var order []string

		bySite := map[string][]attempt{}

		for _, r := range s.Results {
			if bySite[r.Task] == nil {
				order = append(order, r.Task)
			}

			bySite[r.Task] = append(bySite[r.Task], r)
		}

		// In the order of the challenges list, which groups the checks before the real sites.
		slices.SortStableFunc(order, func(a, b string) int { return position(a) - position(b) })

		for _, site := range order {
			attempts, through, plainThrough, vendors := bySite[site], 0, 0, []string{}

			for _, r := range attempts {
				if passed(r.Outcome) {
					through++
				}

				if passed(r.Plain) {
					plainThrough++
				}

				vendors = merge(vendors, r.Vendors)
			}

			last := attempts[len(attempts)-1]
			outcome := last.Outcome

			outcome = mixed(outcome, through, len(attempts))

			seen := strings.Join(vendors, ", ")
			if seen == "" {
				seen = "none seen"
			}

			result := fmt.Sprintf("%s %d of %d", mark(outcome), through, len(attempts))
			if last.Detail != "" && last.Tests != "real site" {
				result += ": " + strings.ReplaceAll(last.Detail, "|", "/")
			}

			if withPlain {
				plainResult := fmt.Sprintf("%s %d of %d", mark(mixed(last.Plain, plainThrough, len(attempts))), plainThrough, len(attempts))
				fmt.Fprintf(&builder, "| [%s](%s) | %s | %s | %s | %s |\n", site, last.URL, last.Tests, result, plainResult, seen)
			} else {
				fmt.Fprintf(&builder, "| [%s](%s) | %s | %s | %s |\n", site, last.URL, last.Tests, result, seen)
			}
		}

		builder.WriteString(plainLine(s))
	}

	if s, ok := load("challenges-agent"); ok {
		fmt.Fprintf(&builder, "\nWith a captcha's checkbox clicked when one shows, as your agent does by default, %s: **%d of %d attempts got through (%.1f%%)** ([results](../%s/challenges-agent.json)).\n",
			s.When[:10], s.Passed, s.Attempts, s.Rate, results)
		builder.WriteString(plainLine(s))
	}

	for _, set := range []string{"stealthbench", "stealthbench-agent"} {
		s, ok := load(set)
		if !ok {
			continue
		}

		how := "only looking at each page, as the benchmark does"
		if s.Mode == "agent" {
			how = "clicking a captcha's checkbox when one shows, as your agent does by default"
		}

		unresolved := ""
		if s.Unresolved > 0 {
			unresolved = fmt.Sprintf(", %d unresolved (up to %.1f%%)", s.Unresolved, s.UpperBound)
		}

		fmt.Fprintf(&builder, "\n**Stealth Bench V2**, 100 hard sites × %d, %s from a %s network, Chrome %s, %s: **%d of %d attempts reached the site (%.1f%%)**%s. Judged by %s with the benchmark's own prompt, so not directly comparable with its published scores ([results](../%s/%s.json)).\n",
			s.Repetitions, s.When[:10], s.Network, major(s.Browser), how, s.Passed, s.Attempts, s.Rate, unresolved, s.Judge, results, set)
		builder.WriteString(plainLine(s))
	}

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

// plainLine says how a plain Chrome did on the same attempts, when the run had one.
func plainLine(s summary) string {
	if s.Plain == nil {
		return ""
	}

	text := fmt.Sprintf("\nA plain Chrome on the same network, opened at the same moment with nothing attached while it loaded and only looking, got through on %d of %d (%.1f%%).",
		s.Plain.Passed, s.Attempts, s.Plain.Rate)

	if s.Plain.Passed > 0 {
		text += fmt.Sprintf(" Where it got through, browserfriend did too on %.1f%% of attempts.", s.Plain.OfReached)
	}

	return text + fmt.Sprintf(" browserfriend alone got through on %d, plain Chrome alone on %d.\n", s.Plain.OnlyBF, s.Plain.OnlyPlain)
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
