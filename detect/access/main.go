// Command access opens bot-protected sites in browserfriend and records whether it got through. Each
// attempt is a fresh profile in a visible Chrome at the default pace, observed at 20 and 60 seconds
// after navigation starts, as Stealth Bench V2 does
// (github.com/browser-use/browser-infra-stealth-bench, stealth_bench/README.md).
//
// Two sets:
//
//   - challenges (default): public pages that each show one kind of bot check (Cloudflare challenges,
//     Turnstile, reCAPTCHA v3's score), scored by the page itself, plus real sites behind bot
//     protection, scored by the judge.
//   - stealthbench: Stealth Bench V2's 100 hard sites, scored by the judge.
//
// Each set runs in one of two modes: watch (-mode watch, the default) only looks, as Stealth Bench does;
// agent (-mode agent) also clicks a captcha's checkbox when one shows, as an agent does with captchas set
// to checkbox, browserfriend's default. With -plain, every attempt is also opened in a plain Chrome at
// the same moment, with nothing attached while it loads, and judged the same way: the control for what
// a browser on the same network gets. It only looks, so it compares with watch mode.
//
// The judge is `claude -p` with Stealth Bench's own prompt and evidence, so its scores are close to
// theirs in method but not directly comparable: their judge is an OpenAI model, and their stock
// browsers ran from a datacenter, not from the network named here.
//
// Run it on demand from a computer on the network you want to measure, and name that network:
//
//	go run ./detect/access -network home
//	go run ./detect/access -network home -set stealthbench -reps 2
//	go run ./detect/access -network home -set stealthbench -reps 2 -mode agent -plain
//
// Raw evidence (page text, screenshots, the decrypted Stealth Bench tasks) stays in detect/out, which
// git ignores: the benchmark's authors ask that its tasks not be published. What is kept in
// detect/results/access is the outcome of each attempt, keyed by task ID, and the table in
// docs/bot-detection.md.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/singh-pk/browserfriend/browser"
)

// attempt is one task opened once.
type attempt struct {
	Task    string   `json:"task_id"`
	URL     string   `json:"url,omitempty"` // challenges only: Stealth Bench's sites are not published
	Tests   string   `json:"tests,omitempty"`
	Rep     int      `json:"repetition"`
	Outcome string   `json:"outcome"` // pass or fail (a challenge's check), else the judge's category
	Detail  string   `json:"detail,omitempty"`
	Vendors []string `json:"vendors,omitempty"`
	Clicked int      `json:"clicked,omitempty"` // agent mode: captcha checkboxes clicked
	Plain   string   `json:"plain,omitempty"`   // with -plain: a plain Chrome's outcome, opened at the same time
}

// summary is a run of one set, kept in detect/results/access/<set>.json.
type summary struct {
	Set         string         `json:"set"`
	Mode        string         `json:"mode"` // watch (Stealth Bench's protocol) or agent (clicks captcha checkboxes)
	Network     string         `json:"network"`
	When        string         `json:"when"`
	Browser     string         `json:"browser"`
	Version     string         `json:"browserfriend"`
	Judge       string         `json:"judge"`
	Protocol    string         `json:"protocol"`
	Dataset     string         `json:"dataset,omitempty"`
	Repetitions int            `json:"repetitions"`
	Attempts    int            `json:"attempts"`
	Passed      int            `json:"passed"`     // accessible or pass
	Unresolved  int            `json:"unresolved"` // uncertain: neither a pass nor a block
	Rate        float64        `json:"pass_pct"`
	UpperBound  float64        `json:"upper_bound_pct"` // if every unresolved attempt had passed
	Counts      map[string]int `json:"counts"`
	Plain       *plainSummary  `json:"plain,omitempty"`
	Results     []attempt      `json:"results"`
	JudgeUSD    float64        `json:"judge_usd"`
}

// plainSummary is how a plain Chrome did on the same tasks at the same time, and how browserfriend did
// where it got through: the sites a person on this network can reach.
type plainSummary struct {
	Passed    int     `json:"passed"`
	Rate      float64 `json:"pass_pct"`
	Both      int     `json:"both_passed"` // attempts where both got through
	OnlyBF    int     `json:"only_browserfriend"`
	OnlyPlain int     `json:"only_plain"`
	OfReached float64 `json:"browserfriend_pct_of_plain"` // browserfriend's rate on the attempts plain Chrome got through
}

var networks = []string{"home", "office", "mobile", "vpn", "datacenter"}

func main() {
	set := flag.String("set", "challenges", "challenges or stealthbench")
	network := flag.String("network", "", "the network this computer is on: "+strings.Join(networks, ", ")+" (required: sites judge the address as much as the browser)")
	only := flag.String("only", "", "task IDs, comma-separated (default: all)")
	reps := flag.Int("reps", 1, "times to open each task, each in a fresh profile (Stealth Bench uses 2)")
	workers := flag.Int("concurrency", 3, "attempts at once, each its own browser")
	model := flag.String("judge", "claude-opus-5-5", "the judge's model")
	mode := flag.String("mode", "watch", "watch: only look, as Stealth Bench does; agent: also click a captcha's checkbox, as an agent does with captchas set to checkbox")
	plain := flag.Bool("plain", false, "also open each attempt in a plain Chrome at the same time (no browserfriend, nothing attached while it loads, only looking), judged the same way: what this network gets; compare it with -mode watch, which only looks too")
	record := flag.Bool("record", true, "write detect/results/access and the docs table (false: a trial run)")

	table := flag.Bool("table", false, "only rewrite the docs table from the kept results")

	flag.Parse()

	if *table {
		if err := writeTable(); err != nil {
			log.Fatal(err)
		}

		return
	}

	if *mode != "watch" && *mode != "agent" {
		log.Fatal("-mode is watch or agent")
	}

	if !slices.Contains(networks, *network) {
		log.Fatalf("-network must be one of %s", strings.Join(networks, ", "))
	}

	out := filepath.Join("detect", "out", "access")

	var tasks []task

	switch *set {
	case "challenges":
		tasks = challenges
	case "stealthbench":
		var err error
		if tasks, err = stealthBench(out); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatalf("-set is challenges or stealthbench")
	}

	if *only != "" {
		ids := strings.Split(*only, ",")
		tasks = slices.DeleteFunc(slices.Clone(tasks), func(t task) bool { return !slices.Contains(ids, t.ID) })
	}

	if len(tasks) == 0 {
		log.Fatal("no tasks")
	}

	build, err := os.MkdirTemp("", "bf-access-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(build)

	executable := filepath.Join(build, "browserfriend")
	if output, err := exec.Command("go", "build", "-o", executable, "./cmd/browserfriend").CombinedOutput(); err != nil {
		log.Fatalf("build: %v %s", err, output)
	}

	version, _ := exec.Command("git", "describe", "--tags", "--always", "--dirty").Output()
	chrome := browser.Find(browser.Config{})
	chromeVersion, _ := exec.Command(chrome, "--version").Output()

	started := time.Now()
	runDir, _ := filepath.Abs(filepath.Join(out, name(*set, *mode)+"-"+started.Format("20060102-150405")))

	type job struct {
		task task
		rep  int
	}

	jobs := make(chan job)
	results := make([]attempt, 0, len(tasks)**reps)
	cost := 0.0

	var (
		mutex sync.Mutex
		group sync.WaitGroup
	)

	ctx := context.Background()

	for worker := range max(1, *workers) {
		group.Go(func() {
			port := 9301 + worker

			for j := range jobs {
				dir := filepath.Join(runDir, fmt.Sprintf("%s-r%d", j.task.ID, j.rep))
				os.MkdirAll(dir, 0o700)

				var (
					plainResult string
					plainSpent  float64
					plainDone   sync.WaitGroup
				)

				if *plain { // at the same moment, so neither visit goes first
					plainDone.Go(func() {
						plainDir := filepath.Join(dir, "plain")
						os.MkdirAll(plainDir, 0o700)
						plainResult, plainSpent = plainOutcome(ctx, *model, plainDir, j.task, plainProbe(ctx, chrome, plainDir, j.task))
					})
				}

				ev := probe(ctx, executable, dir, port, j.task, *mode == "agent")

				plainDone.Wait()

				result := attempt{Task: j.task.ID, Rep: j.rep, Vendors: ev.Vendors, Clicked: len(ev.Clicked), Plain: plainResult}

				if *set == "challenges" {
					result.URL, result.Tests = j.task.URL, j.task.Tests
				}

				spent := plainSpent

				switch {
				case j.task.Check != "" && ev.Check != nil:
					result.Outcome, result.Detail = map[bool]string{true: "pass", false: "fail"}[ev.Check.Pass], ev.Check.Detail
				case j.task.Check != "":
					result.Outcome, result.Detail = "uncertain", firstLine(ev.Error+" "+ev.NavigationError+" the check did not run")
				default:
					v := judge(ctx, *model, dir, ev)
					result.Outcome, spent = v.Classification, spent+v.CostUSD

					if *set == "challenges" { // their reasons quote page text: kept for our own list only
						result.Detail = v.Reason
					}
				}

				log.Printf("%-28s r%d %-11s plain %-11s clicked %d %s %s", j.task.ID, j.rep, result.Outcome, result.Plain, result.Clicked, result.Detail, strings.Join(result.Vendors, ","))

				mutex.Lock()

				results = append(results, result)
				cost += spent

				mutex.Unlock()
			}
		})
	}

	for rep := 1; rep <= *reps; rep++ {
		for _, t := range tasks {
			jobs <- job{t, rep}
		}
	}

	close(jobs)
	group.Wait()

	slices.SortFunc(results, func(a, b attempt) int {
		return strings.Compare(fmt.Sprintf("%s/%03d", a.Task, a.Rep), fmt.Sprintf("%s/%03d", b.Task, b.Rep))
	})

	s := summary{
		Set: *set, Mode: *mode, Network: *network, When: started.Format(time.RFC3339), Version: strings.TrimSpace(string(version)),
		Browser: regexp.MustCompile(`[\d.]+`).FindString(string(chromeVersion)), Judge: *model,
		Protocol:    protocol(*mode),
		Repetitions: *reps, Attempts: len(results), Counts: map[string]int{}, Results: results, JudgeUSD: cost,
	}

	if *set == "stealthbench" {
		s.Dataset = "Stealth_Bench_V2.enc at " + benchCommit[:12] + ", sha256 " + benchSHA256[:12]
	}

	for _, r := range results {
		s.Counts[r.Outcome]++

		switch r.Outcome {
		case "accessible", "pass":
			s.Passed++
		case "uncertain":
			s.Unresolved++
		}
	}

	if *plain {
		s.Plain = comparePlain(results)
	}

	s.Rate = percent(s.Passed, s.Attempts)
	s.UpperBound = percent(s.Passed+s.Unresolved, s.Attempts)

	log.Printf("%s %s: %d of %d attempts got through (%.1f%%, up to %.1f%% with %d unresolved); judge $%.2f; evidence in %s",
		*set, *mode, s.Passed, s.Attempts, s.Rate, s.UpperBound, s.Unresolved, cost, runDir)

	if s.Plain != nil {
		log.Printf("plain Chrome, only looking: %d of %d (%.1f%%); both %d, only browserfriend %d, only plain %d",
			s.Plain.Passed, s.Attempts, s.Plain.Rate, s.Plain.Both, s.Plain.OnlyBF, s.Plain.OnlyPlain)
	}

	data, _ := json.MarshalIndent(s, "", "  ")
	os.WriteFile(filepath.Join(runDir, "summary.json"), append(data, '\n'), 0o600)

	if !*record || *only != "" { // a run of some tasks is a trial: the kept results are whole sets
		return
	}

	if err := save(s); err != nil {
		log.Fatal(err)
	}

	if err := writeTable(); err != nil {
		log.Fatal(err)
	}
}

// name is the results file of a set run in mode: the set alone for watch, Stealth Bench's protocol.
func name(set, mode string) string {
	if mode == "agent" {
		return set + "-agent"
	}

	return set
}

func protocol(mode string) string {
	if mode == "agent" {
		return "Stealth Bench V2 observation (20 s and 60 s), one scroll between, and a captcha's checkbox clicked when one shows (8 s, and after the first observation); judge prompt from stealth_bench/v2/judge.py"
	}

	return "Stealth Bench V2 observation (20 s and 60 s), one scroll between; judge prompt from stealth_bench/v2/judge.py"
}

func passed(outcome string) bool { return outcome == "accessible" || outcome == "pass" }

// comparePlain sets browserfriend's attempts beside the plain Chrome's made at the same time.
func comparePlain(results []attempt) *plainSummary {
	p := &plainSummary{}

	for _, r := range results {
		bf, plain := passed(r.Outcome), passed(r.Plain)

		switch {
		case bf && plain:
			p.Both++
		case bf:
			p.OnlyBF++
		case plain:
			p.OnlyPlain++
		}

		if plain {
			p.Passed++
		}
	}

	p.Rate = percent(p.Passed, len(results))
	p.OfReached = percent(p.Both, p.Passed)

	return p
}

func percent(n, of int) float64 {
	if of == 0 {
		return 0
	}

	return float64(int(1000*float64(n)/float64(of)+0.5)) / 10
}
