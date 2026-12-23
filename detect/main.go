// Command detect runs browserfriend against public bot-detection sites and records what each one
// decides. It builds the server and talks to it over MCP as an agent does: one bf program per site
// opens the page, scrolls like a person, waits, and returns what the site shows. The browser is a
// visible Chrome on a fresh profile at the default pace. Only the extracted verdicts are saved, never
// page text (detector pages show the visitor's IP address): results/<site>.json, a line per result
// in results/history.jsonl, and the tables in the README and docs/bot-detection.md.
//
//	mise run detect                       # every site
//	mise run detect -- -only creepjs,pixelscan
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
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend"
	"github.com/singh-pk/browserfriend/browser"
)

// Result is one site's verdict: human (nothing flagged), bot (something flagged: see Flags), unknown
// (the results could not be read, usually a layout change) or unavailable (the site did not load).
type Result struct {
	Name        string         `json:"name"`
	URL         string         `json:"url"`
	Verdict     string         `json:"verdict"`
	Summary     string         `json:"summary"`
	Checks      map[string]any `json:"checks,omitempty"`
	Flags       []string       `json:"flags,omitempty"`
	FalseAlarms []string       `json:"false_alarms,omitempty"`
	Notes       []string       `json:"notes,omitempty"`
	Browser     string         `json:"browser"`
	Version     string         `json:"browserfriend"`
	When        string         `json:"when"`
	Seconds     float64        `json:"seconds"`
}

// page is what a site's program returns.
type page struct {
	Text  string     `json:"text"`
	Rows  [][]string `json:"rows"`
	Shown []string   `json:"shown"`
}

type detector struct {
	name, url string
	waitMs    int    // after loading and scrolling
	body      string // the rest of the program: returns a page; text() is the page's text
	read      func(shown page, result *Result)
}

const textOnly = `return {text: text()}`

var detectors = []detector{
	{
		"rebrowser", "https://bot-detector.rebrowser.net/", 6000,
		// The trap tests fire only when automation calls into the page's own JavaScript: touch them
		// from browserfriend's isolated world first; they must stay untriggered.
		`bf.query({js: "return [typeof window.dummyFn, !!document.getElementById('detections-json'), document.getElementsByClassName('div').length]"});
bf.wait({ms: 1500}); return {text: text()}`, readRebrowser,
	},
	{
		"sannysoft", "https://bot.sannysoft.com/", 6000,
		`return {rows: bf.query({js: "return [...document.querySelectorAll('tr')].map(tr => [...tr.cells].map(c => c.innerText.trim()))"})}`, readSannysoft,
	},
	{"creepjs", "https://abrahamjuliot.github.io/creepjs/", 10000, textOnly, readCreepJS},
	{"browserscan", "https://www.browserscan.net/bot-detection", 8000, textOnly, readBrowserScan},
	{"deviceandbrowserinfo", "https://deviceandbrowserinfo.com/are_you_a_bot", 6000, textOnly, readDeviceAndBrowserInfo},
	{
		"deviceandbrowserinfo-behaviour", "https://deviceandbrowserinfo.com/are_you_a_bot_interactions", 2000,
		// The site's own demo login form, filled with bf.type and bf.click at the default pace.
		`const s = bf.snapshot({full: true});
const ref = (role, name) => { const m = s.match(new RegExp('\\[' + role + ': ' + name + '[^\\]]*\\]\\((e\\d+)')); if (!m) throw new Error('no ' + role + ' ' + name + ' on the page'); return m[1]; };
const email = ref('textbox', 'Email address'), pw = ref('textbox', 'Password'), login = ref('button', 'Login');
bf.type({ref: email, text: 'test.user@example.com'}); bf.wait({ms: 600});
bf.type({ref: pw, text: 'Dummy!test42'}); bf.wait({ms: 800});
bf.click({ref: login});
for (let i = 0; i < 20; i++) {
  bf.wait({ms: 1000});
  const r = bf.query({js: "const j = document.getElementById('copyJsonBtn'); return j ? j.parentElement.innerText : ''"});
  if (r.includes('isBot')) return {text: r};
}
return {text: ''}`, readDeviceAndBrowserInfoBehaviour,
	},
	{"fingerprint-botd", "https://fingerprintjs.github.io/BotD/main/", 6000, textOnly, readBotD},
	{"incolumitas", "https://bot.incolumitas.com/", 16000, textOnly, readIncolumitas},
	{
		"pixelscan", "https://pixelscan.net/bot-check", 10000,
		`return {text: text(), shown: bf.query({js: "return [...document.querySelectorAll('*')].filter(e => e.children.length === 0 && /Definitely a Human|Bot Behavior Detected/.test(e.textContent)).filter(e => { const r = e.getBoundingClientRect(); for (let n = e; n; n = n.parentElement) { const c = getComputedStyle(n); if (c.display === 'none' || c.visibility === 'hidden' || c.opacity === '0') return false; } return r.width > 0 && r.height > 0; }).map(e => e.textContent.trim())"})}`,
		readPixelscan,
	},
}

func main() {
	only := flag.String("only", "", "site names, comma-separated (default: all)")
	table := flag.Bool("table", false, "only rewrite the tables in the README and docs/bot-detection.md from the kept results")

	flag.Parse()

	if *table {
		if err := writeTables(); err != nil {
			log.Fatal(err)
		}

		return
	}

	dir, err := os.MkdirTemp("", "bf-detect-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)

	executable := filepath.Join(dir, "browserfriend")
	if output, err := exec.Command("go", "build", "-o", executable, "./cmd/browserfriend").CombinedOutput(); err != nil {
		log.Fatalf("build: %v %s", err, output)
	}

	version, _ := exec.Command("git", "describe", "--tags", "--always", "--dirty").Output()

	home := filepath.Join(dir, "home")
	os.MkdirAll(home, 0o700)

	settings, _ := json.Marshal(map[string]any{
		"guard": "off", "program": map[string]any{"time_ms": 180000, "result": 2_000_000},
		"features": map[string]any{"session": true, "network": true, "console": true, "capture": true}, // every feature on: what it adds must not show
	})

	os.WriteFile(filepath.Join(home, "settings.json"), settings, 0o600)
	defer browserfriend.CloseBrowser(home)

	ctx := context.Background()

	session, err := mcp.NewClient(&mcp.Implementation{Name: "detect"}, nil).Connect(ctx, &mcp.CommandTransport{Command: exec.Command(executable, "--home", home)}, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close()

	chromeVersion, _ := exec.Command(browser.Find(browser.Config{}), "--version").Output() // the user agent hides the minor version
	chrome := regexp.MustCompile(`[\d.]+`).FindString(string(chromeVersion))

	bots := 0

	for _, site := range detectors {
		if *only != "" && !slices.Contains(strings.Split(*only, ","), site.name) {
			continue
		}

		result := detect(ctx, session, site)
		if result.Verdict == "unavailable" {
			log.Printf("%s did not load; trying once more", site.name)
			result = detect(ctx, session, site)
		}

		result.Browser, result.Version = chrome, strings.TrimSpace(string(version))
		save(result)
		log.Printf("%-32s %-11s %s", site.name, result.Verdict, result.Summary)

		if result.Verdict == "bot" {
			bots++
		}
	}

	if err := writeTables(); err != nil {
		log.Fatal(err)
	}

	if bots > 0 {
		log.Fatalf("%d sites flag the browser", bots)
	}
}

// run runs a bf program and returns its text: the result's first part. Notes for the agent (a page's
// uncaught errors, say) come after it.
func run(ctx context.Context, session *mcp.ClientSession, code string) (string, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "bf", Arguments: map[string]any{"code": code}})
	if err != nil {
		return "", err
	}

	text := ""

	if len(result.Content) > 0 {
		if first, ok := result.Content[0].(*mcp.TextContent); ok {
			text = first.Text
		}
	}

	if result.IsError {
		return "", fmt.Errorf("%s", text)
	}

	return text, nil
}

func detect(ctx context.Context, session *mcp.ClientSession, site detector) Result {
	start := time.Now()
	url, _ := json.Marshal(site.url)
	code := fmt.Sprintf(`const t = bf.open({url: %s}).tab;
const text = () => bf.query({tab: t, js: "return document.body ? document.body.innerText : ''"});
try {
  bf.wait({ms: 3000}); bf.scroll({dy: 500}); bf.wait({ms: 1200}); bf.scroll({dy: -500}); bf.wait({ms: %d});
  %s
} finally { bf.close({tab: t}); }`, url, site.waitMs, site.body)
	result := Result{Name: site.name, URL: site.url, Checks: map[string]any{}, When: start.Format(time.RFC3339)}

	output, err := run(ctx, session, code)

	var shown page
	switch {
	case err != nil:
		result.Verdict, result.Summary = "unknown", firstLine(err.Error())
	case json.Unmarshal([]byte(output), &shown) != nil:
		result.Verdict, result.Summary = "unknown", "unreadable program result"
	case len(strings.TrimSpace(shown.Text)) < 80 && shown.Rows == nil:
		result.Verdict, result.Summary = "unavailable", "page did not load ("+firstLine(shown.Text)+")"
	default:
		site.read(shown, &result)
	}

	result.Seconds = time.Since(start).Round(100 * time.Millisecond).Seconds()

	return result
}

const results = "detect/results"

func save(result Result) {
	os.MkdirAll(results, 0o755)

	data, _ := json.MarshalIndent(result, "", "  ")
	os.WriteFile(filepath.Join(results, result.Name+".json"), append(data, '\n'), 0o644)

	history, _ := json.Marshal(map[string]any{"name": result.Name, "verdict": result.Verdict, "summary": result.Summary, "browser": result.Browser, "browserfriend": result.Version, "when": result.When})

	file, err := os.OpenFile(filepath.Join(results, "history.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		file.Write(append(history, '\n'))
		file.Close()
	}
}

// writeTables puts the latest result of every site into the README and docs/bot-detection.md, between
// their detect markers.
func writeTables() error {
	if err := writeTable("README.md", ""); err != nil {
		return err
	}

	return writeTable("docs/bot-detection.md", "../")
}

// writeTable puts the latest result of every site into doc, whose links to the results start with up. The
// README's table has a column for each run, the docs' table links each result to its file and says
// when they ran under the table.
func writeTable(doc, up string) error {
	const start, end = "<!-- detect:start -->", "<!-- detect:end -->"

	readme := up == ""

	var builder strings.Builder
	if readme {
		builder.WriteString(start + "\n| Site | Result | Details | Last run |\n|---|---|---|---|\n")
	} else {
		builder.WriteString(start + "\n| Site | Result | Details |\n|---|---|---|\n")
	}

	files, _ := filepath.Glob(filepath.Join(results, "*.json"))
	sort.Strings(files)

	dates, chromes := []string{}, []string{}

	for _, file := range files {
		var result Result
		if data, err := os.ReadFile(file); err != nil || json.Unmarshal(data, &result) != nil {
			continue
		}

		mark := map[string]string{"human": "🟢", "bot": "🔴"}[result.Verdict]
		if mark == "" {
			mark = "⚪"
		}

		major, _, _ := strings.Cut(result.Browser, ".")
		summary := strings.ReplaceAll(result.Summary, "|", "/")

		// A no-break space keeps the mark and the verdict on one line.
		if readme {
			fmt.Fprintf(&builder, "| [%s](%s) | %s\u00a0%s | %s | [%s](%s), Chrome %s |\n", result.Name, result.URL, mark, result.Verdict,
				summary, result.When[:10], file, major)
		} else {
			fmt.Fprintf(&builder, "| [%s](%s) | [%s\u00a0%s](%s%s) | %s |\n", result.Name, result.URL, mark, result.Verdict, up, file, summary)
		}

		if !slices.Contains(dates, result.When[:10]) {
			dates = append(dates, result.When[:10])
		}

		if !slices.Contains(chromes, major) {
			chromes = append(chromes, major)
		}
	}

	if !readme && len(dates) > 0 {
		sort.Strings(dates)
		sort.Strings(chromes)

		when := "on " + dates[0]
		if len(dates) > 1 {
			when = "between " + dates[0] + " and " + dates[len(dates)-1]
		}

		fmt.Fprintf(&builder, "\nLast run %s with Chrome %s. Each result links to its file.\n", when, strings.Join(chromes, " and "))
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

// The readers, one per site: each fills result's checks and flags from what the site showed.

func verdictFromFlags(result *Result, checked int) {
	result.Checks["checked"] = checked
	sort.Strings(result.Flags)

	switch {
	case checked == 0:
		result.Verdict, result.Summary = "unknown", "no results found on the page (layout changed?)"
	case len(result.Flags) > 0:
		result.Verdict, result.Summary = "bot", fmt.Sprintf("%d of %d checks flagged: %s", len(result.Flags), checked, strings.Join(result.Flags, ", "))
	case len(result.FalseAlarms) > 0:
		sort.Strings(result.FalseAlarms)
		result.Verdict, result.Summary = "human", fmt.Sprintf("%d of %d checks pass. Known false alarm on every Chrome: %s",
			checked-len(result.FalseAlarms), checked, strings.Join(result.FalseAlarms, ", "))
	default:
		result.Verdict, result.Summary = "human", fmt.Sprintf("all %d checks pass", checked)
	}
}

// rebrowser: a row per test with 🟢 / 🔴 / 🟡 / ⚪ (not triggered).
func readRebrowser(shown page, result *Result) {
	pattern := regexp.MustCompile(`^(🟢|🔴|🟡|⚪️?)\s*(\w+)`)
	checked, untriggered := 0, []string{}

	for _, line := range lines(shown.Text) {
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}

		checked++

		switch match[1] {
		case "🔴", "🟡":
			result.Checks[match[2]] = map[string]string{"🔴": "fail", "🟡": "warn"}[match[1]]
			result.Flags = append(result.Flags, match[2])
		case "🟢":
			result.Checks[match[2]] = "pass"
		default:
			result.Checks[match[2]] = "not triggered"
			untriggered = append(untriggered, match[2])
		}
	}

	result.Notes = append(result.Notes, "Not triggered (⚪) is the safe result for the trap tests ("+strings.Join(untriggered, ", ")+"): they fire only when automation calls into the page's own JavaScript. The run touches them from browserfriend's isolated world first; they must stay ⚪.")
	verdictFromFlags(result, checked)
}

// sannysoft: the intoli table (passed / failed) and the fpscanner table (ok / FAIL).
func readSannysoft(shown page, result *Result) {
	checked := 0

	for _, row := range shown.Rows {
		if len(row) < 2 {
			continue
		}

		name, outcome := row[0], strings.TrimSpace(strings.ToLower(strings.Join(row[1:], " ")))
		switch {
		case strings.Contains(outcome, "failed") || outcome == "fail":
			checked++
			result.Checks[name] = "fail"
			result.Flags = append(result.Flags, name)
		case strings.Contains(outcome, "passed") || strings.HasPrefix(outcome, "ok"):
			checked++
			result.Checks[name] = "pass"
		}
	}

	verdictFromFlags(result, checked)
}

// creepjs: headless and stealth likelihood. "like headless" counts weak hints that real desktop Chrome
// also shows.
func readCreepJS(shown page, result *Result) {
	get := func(pattern string) (int, bool) {
		match := regexp.MustCompile(pattern).FindStringSubmatch(shown.Text)
		if match == nil {
			return 0, false
		}

		value, _ := strconv.Atoi(match[1])

		return value, true
	}

	like, foundLike := get(`(\d+)% like headless`)
	headless, foundHeadless := get(`(\d+)% headless`)

	stealth, foundStealth := get(`(\d+)% stealth`)
	if !(foundLike && foundHeadless && foundStealth) {
		result.Verdict, result.Summary = "unknown", "headless / stealth scores not found (still computing, or layout changed)"
		return
	}

	result.Checks["like_headless_pct"], result.Checks["headless_pct"], result.Checks["stealth_pct"] = like, headless, stealth
	result.Notes = append(result.Notes, "\"like headless\" counts weak hints that normal desktop Chrome also shows; the verdict uses headless and stealth.")

	if headless > 0 || stealth > 0 {
		result.Verdict, result.Summary = "bot", fmt.Sprintf("headless %d%%, stealth %d%% (like headless %d%%)", headless, stealth, like)
		result.Flags = []string{"headless or stealth score above 0"}

		return
	}

	result.Verdict, result.Summary = "human", fmt.Sprintf("headless 0%%, stealth 0%% (like headless %d%%, normal for desktop Chrome)", like)
}

// browserscan: label then result lines ("WebDriver" / "Normal").
func readBrowserScan(shown page, result *Result) {
	body := shown.Text
	if i := strings.Index(body, "Browser bot detection guide"); i >= 0 {
		body = body[i:] // the page header repeats the labels as menu items
	}

	known := map[string]bool{"WebDriver": true, "WebDriver Advance": true, "Selenium": true, "NightmareJS": true, "PhantomJS": true, "Awesomium": true, "Cef": true, "CefSharp": true, "Coaches": true, "FMiner": true, "Born": true, "Phantomas": true, "Rhino": true, "Webdriverio": true, "Headless Chrome": true, "CDP": true, "Dev Tool": true}

	bodyLines, checked := lines(body), 0
	for i := 0; i+1 < len(bodyLines); i++ {
		if !known[bodyLines[i]] {
			continue
		}

		checked++

		result.Checks[bodyLines[i]] = bodyLines[i+1]
		if bodyLines[i+1] != "Normal" {
			result.Flags = append(result.Flags, bodyLines[i]+": "+bodyLines[i+1])
		}
	}

	allLines := lines(shown.Text)
	for i, line := range allLines {
		if line == "Test Results:" && i+1 < len(allLines) {
			result.Checks["overall"] = allLines[i+1]
			if allLines[i+1] != "Normal" {
				result.Flags = append(result.Flags, "overall: "+allLines[i+1])
			}
		}
	}

	verdictFromFlags(result, checked)
}

// isBot reads deviceandbrowserinfo's {"isBot": ..., "details": {...}} after marker.
func isBot(shown page, marker string, result *Result) {
	var reply struct {
		IsBot   bool           `json:"isBot"`
		Details map[string]any `json:"details"`
	}
	if !jsonAfter(shown.Text, marker, &reply) {
		result.Verdict, result.Summary = "unknown", "result JSON not found"
		return
	}

	checked := 0

	for key, value := range reply.Details {
		if flagged, ok := value.(bool); ok {
			checked++

			result.Checks[key] = flagged
			if flagged {
				result.Flags = append(result.Flags, key)
			}
		}
	}

	verdictFromFlags(result, checked)

	result.Checks["isBot"] = reply.IsBot
	if reply.IsBot && result.Verdict != "bot" {
		result.Verdict, result.Summary = "bot", "isBot true"
	}
}

func readDeviceAndBrowserInfo(shown page, result *Result) {
	isBot(shown, "Raw detection details", result)
}

func readDeviceAndBrowserInfoBehaviour(shown page, result *Result) {
	result.Notes = append(result.Notes, "The site's demo login form, filled with bf.type and bf.click at the default pace: an email, a throwaway password, Login.")
	isBot(shown, "", result)
}

// BotD: detection result and per-detector results.
func readBotD(shown page, result *Result) {
	var (
		overall struct {
			Bot bool `json:"bot"`
		}
		perDetector map[string]struct {
			Bot bool `json:"bot"`
		}
	)
	if !jsonAfter(shown.Text, "Detection result:", &overall) || !jsonAfter(shown.Text, "Detectors:", &perDetector) {
		result.Verdict, result.Summary = "unknown", "result JSON not found"
		return
	}

	for name, verdict := range perDetector {
		result.Checks[name] = verdict.Bot
		if verdict.Bot {
			result.Flags = append(result.Flags, name)
		}
	}

	result.Checks["bot"] = overall.Bot
	verdictFromFlags(result, len(perDetector))

	if overall.Bot && result.Verdict != "bot" {
		result.Verdict, result.Summary = "bot", "bot true"
	}
}

// incolumitas: the new tests and the old intoli / fpscanner tables. fpscanner's WEBDRIVER check fails
// on every current Chrome ('webdriver' in navigator is always true; the value is false): a false alarm,
// noted and counted, not flagged.
func readIncolumitas(shown page, result *Result) {
	checked := 0

	var newTests map[string]string
	if jsonAfter(shown.Text, "New Detection Tests", &newTests) {
		for name, value := range newTests {
			checked++

			result.Checks[name] = value
			if value != "OK" {
				result.Flags = append(result.Flags, name)
			}
		}
	}

	var old map[string]map[string]string
	if jsonAfter(shown.Text, "Old Bot Detection Tests", &old) {
		for group, tests := range old {
			for name, value := range tests {
				checked++

				result.Checks[group+"."+name] = value
				switch {
				case value == "OK":
				case group == "fpscanner" && name == "WEBDRIVER":
					result.Notes = append(result.Notes, "fpscanner.WEBDRIVER FAIL is a known false alarm: it tests 'webdriver' in navigator, true on every current Chrome (navigator.webdriver is false).")
					result.FalseAlarms = append(result.FalseAlarms, group+"."+name)
				default:
					result.Flags = append(result.Flags, group+"."+name)
				}
			}
		}
	}

	if match := regexp.MustCompile(`Your Behavioral Score: ([0-9]*\.?[0-9]+)`).FindStringSubmatch(shown.Text); match != nil {
		result.Checks["behavioralClassificationScore"] = match[1]
		if score, _ := strconv.ParseFloat(match[1], 64); score < 0.5 {
			result.Flags = append(result.Flags, "behavioral score "+match[1])
		}
	} else {
		result.Notes = append(result.Notes, "The behavioural score did not appear; not counted.")
	}

	verdictFromFlags(result, checked)
}

// pixelscan: both verdicts are in the page; the visible one counts.
func readPixelscan(shown page, result *Result) {
	pageLines, checked := lines(shown.Text), 0
	for i := 0; i+1 < len(pageLines); i++ {
		if pageLines[i+1] == "Clear" || pageLines[i+1] == "Detected" {
			checked++

			result.Checks[pageLines[i]] = pageLines[i+1]
			if pageLines[i+1] == "Detected" {
				result.Flags = append(result.Flags, pageLines[i])
			}
		}
	}

	result.Checks["verdict_shown"] = strings.Join(shown.Shown, " / ")
	verdictFromFlags(result, checked)

	if len(shown.Shown) != 1 || !strings.Contains(shown.Shown[0], "Human") {
		result.Verdict, result.Summary = "bot", "shown verdict: "+strings.Join(shown.Shown, " / ")
	} else if result.Verdict == "human" {
		result.Summary = "\"You're Definitely a Human\", " + result.Summary
	}
}

// jsonAfter decodes the first JSON object after marker in text.
func jsonAfter(text, marker string, target any) bool {
	markerAt := strings.Index(text, marker)
	if markerAt < 0 {
		return false
	}

	braceOffset := strings.Index(text[markerAt:], "{")
	if braceOffset < 0 {
		return false
	}

	return json.NewDecoder(strings.NewReader(text[markerAt+braceOffset:])).Decode(target) == nil
}

func lines(text string) []string {
	var out []string

	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}

	return out
}

func firstLine(text string) string {
	if all := lines(text); len(all) > 0 {
		return all[0]
	}

	return "empty"
}
