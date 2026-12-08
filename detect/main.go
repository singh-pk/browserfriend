// Command detect runs browserfriend against public bot-detection sites and records what each one
// decides. It builds the server and talks to it over MCP as an agent does: one bf program per site
// opens the page, scrolls like a person, waits, and returns what the site shows. The browser is a
// visible Chrome on a fresh profile at the default pace. Only the extracted verdicts are saved, never
// page text (detector pages show the visitor's IP address): results/<site>.json, a line per result
// in results/history.jsonl, and the table in SECURITY.md.
//
//	mise run detect                       # every site
//	mise run detect -- -only creepjs,pixelscan
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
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
	read      func(p page, r *Result)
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
	{"creepjs", "https://abrahamjuliot.github.io/creepjs/", 10000, textOnly, readCreep},
	{"browserscan", "https://www.browserscan.net/bot-detection", 8000, textOnly, readBrowserScan},
	{"deviceandbrowserinfo", "https://deviceandbrowserinfo.com/are_you_a_bot", 6000, textOnly, readDABI},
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
return {text: ''}`, readDABIBehaviour,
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
	flag.Parse()
	dir, err := os.MkdirTemp("", "bf-detect-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	exe := filepath.Join(dir, "browserfriend")
	if b, err := exec.Command("go", "build", "-o", exe, "./cmd/browserfriend").CombinedOutput(); err != nil {
		log.Fatalf("build: %v %s", err, b)
	}
	version, _ := exec.Command("git", "describe", "--tags", "--always", "--dirty").Output()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	home := filepath.Join(dir, "home")
	os.MkdirAll(home, 0o700)
	set, _ := json.Marshal(map[string]any{
		"browser": map[string]any{"port": port}, "guard": "off",
		"program": map[string]any{"time_ms": 180000, "result": 2_000_000},
	})
	os.WriteFile(filepath.Join(home, "settings.json"), set, 0o600)
	defer browser.Close(browser.Config{ProfileDir: filepath.Join(home, "profile"), SessionFile: filepath.Join(home, "browser-session"), Port: port})

	ctx := context.Background()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "detect"}, nil).Connect(ctx, &mcp.CommandTransport{Command: exec.Command(exe, "--home", home)}, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer cs.Close()
	v, _ := exec.Command(browser.Find(browser.Config{}), "--version").Output() // the user agent hides the minor version
	chrome := regexp.MustCompile(`[\d.]+`).FindString(string(v))

	bots := 0
	for _, d := range detectors {
		if *only != "" && !slices.Contains(strings.Split(*only, ","), d.name) {
			continue
		}
		r := detect(ctx, cs, d)
		if r.Verdict == "unavailable" {
			log.Printf("%s did not load; trying once more", d.name)
			r = detect(ctx, cs, d)
		}
		r.Browser, r.Version = chrome, strings.TrimSpace(string(version))
		save(r)
		log.Printf("%-32s %-11s %s", d.name, r.Verdict, r.Summary)
		if r.Verdict == "bot" {
			bots++
		}
	}
	if err := writeTable(); err != nil {
		log.Fatal(err)
	}
	if bots > 0 {
		log.Fatalf("%d sites flag the browser", bots)
	}
}

// run runs a bf program and returns its text.
func run(ctx context.Context, cs *mcp.ClientSession, code string) (string, error) {
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "bf", Arguments: map[string]any{"code": code}})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	if res.IsError {
		return "", fmt.Errorf("%s", b.String())
	}
	return b.String(), nil
}

func detect(ctx context.Context, cs *mcp.ClientSession, d detector) Result {
	start := time.Now()
	u, _ := json.Marshal(d.url)
	code := fmt.Sprintf(`const t = bf.open({url: %s}).tab;
const text = () => bf.query({tab: t, js: "return document.body ? document.body.innerText : ''"});
try {
  bf.wait({ms: 3000}); bf.scroll({dy: 500}); bf.wait({ms: 1200}); bf.scroll({dy: -500}); bf.wait({ms: %d});
  %s
} finally { bf.close({tab: t}); }`, u, d.waitMs, d.body)
	r := Result{Name: d.name, URL: d.url, Checks: map[string]any{}, When: start.Format(time.RFC3339)}
	out, err := run(ctx, cs, code)
	var p page
	switch {
	case err != nil:
		r.Verdict, r.Summary = "unknown", firstLine(err.Error())
	case json.Unmarshal([]byte(out), &p) != nil:
		r.Verdict, r.Summary = "unknown", "unreadable program result"
	case len(strings.TrimSpace(p.Text)) < 80 && p.Rows == nil:
		r.Verdict, r.Summary = "unavailable", "page did not load ("+firstLine(p.Text)+")"
	default:
		d.read(p, &r)
	}
	r.Seconds = time.Since(start).Round(100 * time.Millisecond).Seconds()
	return r
}

const results = "detect/results"

func save(r Result) {
	os.MkdirAll(results, 0o755)
	b, _ := json.MarshalIndent(r, "", "  ")
	os.WriteFile(filepath.Join(results, r.Name+".json"), append(b, '\n'), 0o644)
	h, _ := json.Marshal(map[string]any{"name": r.Name, "verdict": r.Verdict, "summary": r.Summary, "browser": r.Browser, "browserfriend": r.Version, "when": r.When})
	f, err := os.OpenFile(filepath.Join(results, "history.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		f.Write(append(h, '\n'))
		f.Close()
	}
}

// writeTable puts the latest result of every site into SECURITY.md, between its detect markers.
func writeTable() error {
	const doc, start, end = "SECURITY.md", "<!-- detect:start -->", "<!-- detect:end -->"
	var b strings.Builder
	b.WriteString(start + "\n| Site | Result | Details | Last run |\n|---|---|---|---|\n")
	files, _ := filepath.Glob(filepath.Join(results, "*.json"))
	sort.Strings(files)
	for _, f := range files {
		var r Result
		if data, err := os.ReadFile(f); err != nil || json.Unmarshal(data, &r) != nil {
			continue
		}
		mark := map[string]string{"human": "🟢", "bot": "🔴"}[r.Verdict]
		if mark == "" {
			mark = "⚪"
		}
		major, _, _ := strings.Cut(r.Browser, ".")
		// A no-break space keeps the mark and the verdict on one line.
		fmt.Fprintf(&b, "| [%s](%s) | %s\u00a0%s | %s | [%s](%s), Chrome %s |\n", r.Name, r.URL, mark, r.Verdict,
			strings.ReplaceAll(r.Summary, "|", "/"), r.When[:10], f, major)
	}
	b.WriteString(end)
	s, err := os.ReadFile(doc)
	if err != nil {
		return err
	}
	i, j := strings.Index(string(s), start), strings.Index(string(s), end)
	if i < 0 || j < i {
		return fmt.Errorf("%s has no %s ... %s", doc, start, end)
	}
	return os.WriteFile(doc, []byte(string(s[:i])+b.String()+string(s[j+len(end):])), 0o644)
}

// The readers, one per site: each fills r's checks and flags from what the site showed.

func verdictFromFlags(r *Result, checked int) {
	r.Checks["checked"] = checked
	sort.Strings(r.Flags)
	switch {
	case checked == 0:
		r.Verdict, r.Summary = "unknown", "no results found on the page (layout changed?)"
	case len(r.Flags) > 0:
		r.Verdict, r.Summary = "bot", fmt.Sprintf("%d of %d checks flagged: %s", len(r.Flags), checked, strings.Join(r.Flags, ", "))
	case len(r.FalseAlarms) > 0:
		sort.Strings(r.FalseAlarms)
		r.Verdict, r.Summary = "human", fmt.Sprintf("%d of %d checks pass; known false alarm on every Chrome: %s",
			checked-len(r.FalseAlarms), checked, strings.Join(r.FalseAlarms, ", "))
	default:
		r.Verdict, r.Summary = "human", fmt.Sprintf("all %d checks pass", checked)
	}
}

// rebrowser: a row per test with 🟢 / 🔴 / 🟡 / ⚪ (not triggered).
func readRebrowser(p page, r *Result) {
	re := regexp.MustCompile(`^(🟢|🔴|🟡|⚪️?)\s*(\w+)`)
	n, white := 0, []string{}
	for _, l := range lines(p.Text) {
		m := re.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n++
		switch m[1] {
		case "🔴", "🟡":
			r.Checks[m[2]] = map[string]string{"🔴": "fail", "🟡": "warn"}[m[1]]
			r.Flags = append(r.Flags, m[2])
		case "🟢":
			r.Checks[m[2]] = "pass"
		default:
			r.Checks[m[2]] = "not triggered"
			white = append(white, m[2])
		}
	}
	r.Notes = append(r.Notes, "Not triggered (⚪) is the safe result for the trap tests ("+strings.Join(white, ", ")+"): they fire only when automation calls into the page's own JavaScript. The run touches them from browserfriend's isolated world first; they must stay ⚪.")
	verdictFromFlags(r, n)
}

// sannysoft: the intoli table (passed / failed) and the fpscanner table (ok / FAIL).
func readSannysoft(p page, r *Result) {
	n := 0
	for _, row := range p.Rows {
		if len(row) < 2 {
			continue
		}
		name, res := row[0], strings.TrimSpace(strings.ToLower(strings.Join(row[1:], " ")))
		switch {
		case strings.Contains(res, "failed") || res == "fail":
			n++
			r.Checks[name] = "fail"
			r.Flags = append(r.Flags, name)
		case strings.Contains(res, "passed") || strings.HasPrefix(res, "ok"):
			n++
			r.Checks[name] = "pass"
		}
	}
	verdictFromFlags(r, n)
}

// creepjs: headless and stealth likelihood. "like headless" counts weak hints that real desktop Chrome
// also shows.
func readCreep(p page, r *Result) {
	get := func(re string) (int, bool) {
		m := regexp.MustCompile(re).FindStringSubmatch(p.Text)
		if m == nil {
			return 0, false
		}
		v, _ := strconv.Atoi(m[1])
		return v, true
	}
	like, ok1 := get(`(\d+)% like headless`)
	head, ok2 := get(`(\d+)% headless`)
	stealth, ok3 := get(`(\d+)% stealth`)
	if !(ok1 && ok2 && ok3) {
		r.Verdict, r.Summary = "unknown", "headless / stealth scores not found (still computing, or layout changed)"
		return
	}
	r.Checks["like_headless_pct"], r.Checks["headless_pct"], r.Checks["stealth_pct"] = like, head, stealth
	r.Notes = append(r.Notes, "\"like headless\" counts weak hints that normal desktop Chrome also shows; the verdict uses headless and stealth.")
	if head > 0 || stealth > 0 {
		r.Verdict, r.Summary = "bot", fmt.Sprintf("headless %d%%, stealth %d%% (like headless %d%%)", head, stealth, like)
		r.Flags = []string{"headless or stealth score above 0"}
		return
	}
	r.Verdict, r.Summary = "human", fmt.Sprintf("headless 0%%, stealth 0%% (like headless %d%%, normal for desktop Chrome)", like)
}

// browserscan: label then result lines ("WebDriver" / "Normal").
func readBrowserScan(p page, r *Result) {
	body := p.Text
	if i := strings.Index(body, "Browser bot detection guide"); i >= 0 {
		body = body[i:] // the page header repeats the labels as menu items
	}
	known := map[string]bool{"WebDriver": true, "WebDriver Advance": true, "Selenium": true, "NightmareJS": true, "PhantomJS": true, "Awesomium": true, "Cef": true, "CefSharp": true, "Coaches": true, "FMiner": true, "Born": true, "Phantomas": true, "Rhino": true, "Webdriverio": true, "Headless Chrome": true, "CDP": true, "Dev Tool": true}
	ls, n := lines(body), 0
	for i := 0; i+1 < len(ls); i++ {
		if !known[ls[i]] {
			continue
		}
		n++
		r.Checks[ls[i]] = ls[i+1]
		if ls[i+1] != "Normal" {
			r.Flags = append(r.Flags, ls[i]+": "+ls[i+1])
		}
	}
	all := lines(p.Text)
	for i, l := range all {
		if l == "Test Results:" && i+1 < len(all) {
			r.Checks["overall"] = all[i+1]
			if all[i+1] != "Normal" {
				r.Flags = append(r.Flags, "overall: "+all[i+1])
			}
		}
	}
	verdictFromFlags(r, n)
}

// isBot reads deviceandbrowserinfo's {"isBot": ..., "details": {...}} after marker.
func isBot(p page, marker string, r *Result) {
	var v struct {
		IsBot   bool           `json:"isBot"`
		Details map[string]any `json:"details"`
	}
	if !jsonAfter(p.Text, marker, &v) {
		r.Verdict, r.Summary = "unknown", "result JSON not found"
		return
	}
	n := 0
	for k, val := range v.Details {
		if b, ok := val.(bool); ok {
			n++
			r.Checks[k] = b
			if b {
				r.Flags = append(r.Flags, k)
			}
		}
	}
	verdictFromFlags(r, n)
	r.Checks["isBot"] = v.IsBot
	if v.IsBot && r.Verdict != "bot" {
		r.Verdict, r.Summary = "bot", "isBot true"
	}
}

func readDABI(p page, r *Result) { isBot(p, "Raw detection details", r) }

func readDABIBehaviour(p page, r *Result) {
	r.Notes = append(r.Notes, "The site's demo login form, filled with bf.type and bf.click at the default pace: an email, a throwaway password, Login.")
	isBot(p, "", r)
}

// BotD: detection result and per-detector results.
func readBotD(p page, r *Result) {
	var res struct {
		Bot bool `json:"bot"`
	}
	var dets map[string]struct {
		Bot bool `json:"bot"`
	}
	if !jsonAfter(p.Text, "Detection result:", &res) || !jsonAfter(p.Text, "Detectors:", &dets) {
		r.Verdict, r.Summary = "unknown", "result JSON not found"
		return
	}
	for k, d := range dets {
		r.Checks[k] = d.Bot
		if d.Bot {
			r.Flags = append(r.Flags, k)
		}
	}
	r.Checks["bot"] = res.Bot
	verdictFromFlags(r, len(dets))
	if res.Bot && r.Verdict != "bot" {
		r.Verdict, r.Summary = "bot", "bot true"
	}
}

// incolumitas: the new tests and the old intoli / fpscanner tables. fpscanner's WEBDRIVER check fails
// on every current Chrome ('webdriver' in navigator is always true; the value is false): a false alarm,
// noted and counted, not flagged.
func readIncolumitas(p page, r *Result) {
	n := 0
	var newTests map[string]string
	if jsonAfter(p.Text, "New Detection Tests", &newTests) {
		for k, v := range newTests {
			n++
			r.Checks[k] = v
			if v != "OK" {
				r.Flags = append(r.Flags, k)
			}
		}
	}
	var old map[string]map[string]string
	if jsonAfter(p.Text, "Old Bot Detection Tests", &old) {
		for group, tests := range old {
			for k, v := range tests {
				n++
				r.Checks[group+"."+k] = v
				switch {
				case v == "OK":
				case group == "fpscanner" && k == "WEBDRIVER":
					r.Notes = append(r.Notes, "fpscanner.WEBDRIVER FAIL is a known false alarm: it tests 'webdriver' in navigator, true on every current Chrome (navigator.webdriver is false).")
					r.FalseAlarms = append(r.FalseAlarms, group+"."+k)
				default:
					r.Flags = append(r.Flags, group+"."+k)
				}
			}
		}
	}
	if m := regexp.MustCompile(`Your Behavioral Score: ([0-9]*\.?[0-9]+)`).FindStringSubmatch(p.Text); m != nil {
		r.Checks["behavioralClassificationScore"] = m[1]
		if s, _ := strconv.ParseFloat(m[1], 64); s < 0.5 {
			r.Flags = append(r.Flags, "behavioral score "+m[1])
		}
	} else {
		r.Notes = append(r.Notes, "The behavioural score did not appear; not counted.")
	}
	verdictFromFlags(r, n)
}

// pixelscan: both verdicts are in the page; the visible one counts.
func readPixelscan(p page, r *Result) {
	ls, n := lines(p.Text), 0
	for i := 0; i+1 < len(ls); i++ {
		if ls[i+1] == "Clear" || ls[i+1] == "Detected" {
			n++
			r.Checks[ls[i]] = ls[i+1]
			if ls[i+1] == "Detected" {
				r.Flags = append(r.Flags, ls[i])
			}
		}
	}
	r.Checks["verdict_shown"] = strings.Join(p.Shown, " / ")
	verdictFromFlags(r, n)
	if len(p.Shown) != 1 || !strings.Contains(p.Shown[0], "Human") {
		r.Verdict, r.Summary = "bot", "shown verdict: "+strings.Join(p.Shown, " / ")
	} else if r.Verdict == "human" {
		r.Summary = "\"You're Definitely a Human\"; " + r.Summary
	}
}

// jsonAfter decodes the first JSON object after marker in text.
func jsonAfter(text, marker string, v any) bool {
	i := strings.Index(text, marker)
	if i < 0 {
		return false
	}
	j := strings.Index(text[i:], "{")
	if j < 0 {
		return false
	}
	start, depth := i+j, 0
	for k := start; k < len(text); k++ {
		switch text[k] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return json.Unmarshal([]byte(text[start:k+1]), v) == nil
			}
		}
	}
	return false
}

func lines(s string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func firstLine(s string) string {
	if ls := lines(s); len(ls) > 0 {
		return ls[0]
	}
	return "empty"
}
