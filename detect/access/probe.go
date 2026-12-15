package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend"
	"github.com/singh-pk/browserfriend/cdp"
)

// evidence is what one attempt saw, in Stealth Bench's access.json shape so its judge prompt reads
// it unchanged.
type evidence struct {
	TaskID          string     `json:"task_id"`
	RequestedURL    string     `json:"requested_url"`
	Snapshots       []snapshot `json:"snapshots"`
	Responses       []response `json:"responses"`
	NavigationError string     `json:"navigation_error,omitempty"`
	Observation     int        `json:"observation_seconds"`
	Protocol        string     `json:"protocol"`
	CapturedAt      string     `json:"captured_at"`
	Vendors         []string   `json:"vendors,omitempty"` // bot-protection signals seen: never shown to the judge
	Check           *check     `json:"check,omitempty"`   // a challenge's own result at the final observation
	Clicked         []string   `json:"clicked,omitempty"` // agent mode: the captcha checkboxes clicked; never shown to the judge
	Error           string     `json:"acquisition_error,omitempty"`
}

type snapshot struct {
	URL          string  `json:"url"`
	Elapsed      float64 `json:"elapsed_seconds"`
	Title        string  `json:"title,omitempty"`
	Text         string  `json:"text,omitempty"`
	Screenshot   string  `json:"screenshot,omitempty"`
	CaptureError string  `json:"capture_error,omitempty"`
}

type response struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
}

type check struct {
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

// The observation times, as Stealth Bench V2: from the start of navigation.
var observeAt = []time.Duration{20 * time.Second, 60 * time.Second}

// probe opens t once in a browserfriend with a fresh profile on port, and writes access.json and the
// screenshots to dir. Between the observations it scrolls down and back like a person reading, at the
// default pace. In watch mode nothing else is done on the page, as Stealth Bench does. In agent mode it
// also clicks a captcha's checkbox when the page shows one, as an agent does with captchas set to
// checkbox: about 8 s in, and again after the first observation if the box is still there.
func probe(ctx context.Context, executable, dir string, port int, t task, agent bool) evidence {
	ev := evidence{
		TaskID: t.ID, RequestedURL: t.URL, Observation: int(observeAt[len(observeAt)-1].Seconds()),
		Protocol: "stealth-access-v2.2-60s (browserfriend)", CapturedAt: time.Now().UTC().Format(time.RFC3339),
	}

	defer func() {
		data, _ := json.MarshalIndent(ev, "", "  ")
		os.WriteFile(filepath.Join(dir, "access.json"), data, 0o600)
	}()

	home := filepath.Join(dir, "home")
	os.MkdirAll(home, 0o700)

	settings, _ := json.Marshal(map[string]any{
		"browser":  map[string]any{"port": port},
		"guard":    "off", // the judge gets the page as it is; it treats page text as untrusted
		"captchas": map[bool]string{true: "checkbox", false: "person"}[agent],
		"program":  map[string]any{"time_ms": 90000, "result": 2_000_000},
	})
	os.WriteFile(filepath.Join(home, "settings.json"), settings, 0o600)

	defer os.RemoveAll(home) // after the browser closes: the profile's cookies and page data stay out of the results
	defer browserfriend.CloseBrowser(home)

	session, err := mcp.NewClient(&mcp.Implementation{Name: "access"}, nil).Connect(ctx, &mcp.CommandTransport{Command: exec.Command(executable, "--home", home)}, nil)
	if err != nil {
		ev.Error = err.Error()
		return ev
	}
	defer session.Close()

	url, _ := json.Marshal(t.URL)
	start := time.Now()

	// Opening waits for the page; Stealth Bench gives navigation 20 seconds and observes either way.
	opened, err := run(ctx, session, fmt.Sprintf(`let tab = '', error = '';
try { tab = bf.open({url: %s}).tab; } catch (e) {
  error = String(e.message || e);
  const all = bf.tabs(), last = all[all.length - 1];
  if (last) tab = typeof last === 'string' ? last : last.tab || last.id || '';
}
return {tab, error}`, url))

	var tab struct {
		Tab   string `json:"tab"`
		Error string `json:"error"`
	}

	if err != nil {
		// A page that never finishes loading can use up the whole program: it is still observed, as
		// Stealth Bench observes after a navigation timeout, in the tab the program left open.
		tab.Error = err.Error()
		opened, err = run(ctx, session, `const all = bf.tabs(), last = all[all.length - 1];
return {tab: last ? (typeof last === 'string' ? last : last.tab || last.id || '') : ''}`)
	}

	if err == nil {
		json.Unmarshal([]byte(opened), &tab)
	}

	if tab.Tab == "" {
		ev.Error = firstLine(tab.Error + " (no tab to observe)")
		return ev
	}

	ev.NavigationError = firstLine(tab.Error)
	tabJSON, _ := json.Marshal(tab.Tab)

	clickCheckbox := func() {
		if clicked, err := run(ctx, session, fmt.Sprintf(clickJS, tabJSON)); err == nil && clicked != "" && clicked != `""` {
			ev.Clicked = append(ev.Clicked, fmt.Sprintf("%.0fs %s", time.Since(start).Seconds(), strings.Trim(clicked, `"`)))
		}
	}

	if agent {
		time.Sleep(time.Until(start.Add(8 * time.Second)))
		clickCheckbox()
	}

	for i, at := range observeAt {
		if i > 0 { // a person glances down the page and back up
			if agent {
				clickCheckbox()
			}

			run(ctx, session, fmt.Sprintf(`bf.scroll({tab: %s, dy: 450}); bf.wait({tab: %[1]s, ms: 1500}); bf.scroll({tab: %[1]s, dy: -450}); return ''`, tabJSON))
		}

		time.Sleep(time.Until(start.Add(at)))

		shot := snapshot{Elapsed: time.Since(start).Round(time.Millisecond).Seconds()}

		read, err := run(ctx, session, fmt.Sprintf(`return bf.query({tab: %s, js: %s})`, tabJSON, mustJSON(captureJS(t.Check))))

		var captured struct {
			URL     string   `json:"url"`
			Title   string   `json:"title"`
			Text    string   `json:"text"`
			Status  int      `json:"status"`
			Vendors []string `json:"vendors"`
			Check   *check   `json:"check"`
		}

		switch {
		case err != nil:
			shot.CaptureError = firstLine(err.Error())
		case json.Unmarshal([]byte(read), &captured) != nil:
			shot.CaptureError = "unreadable capture"
		default:
			shot.URL, shot.Title, shot.Text = captured.URL, captured.Title, captured.Text
			ev.Vendors, ev.Check = merge(ev.Vendors, captured.Vendors), captured.Check

			if i == 0 && captured.Status > 0 {
				ev.Responses = append(ev.Responses, response{URL: captured.URL, Status: captured.Status})
			}
		}

		name := fmt.Sprintf("access-%d.png", i)
		if err := screenshot(ctx, home, captured.URL, filepath.Join(dir, name)); err != nil {
			shot.CaptureError = strings.TrimSpace(shot.CaptureError + " screenshot: " + firstLine(err.Error()))
		} else {
			shot.Screenshot = name
		}

		ev.Snapshots = append(ev.Snapshots, shot)
	}

	ev.Vendors = merge(ev.Vendors, cookieVendors(ctx, home))

	return ev
}

// clickJS clicks the checkbox of a captcha that asks for one, as an agent does with captchas set to
// checkbox: a checkbox read from inside a frame (its ref has a dot: a page's own checkbox has none)
// whose label asks whether the visitor is human. It returns what it clicked, or ”.
const clickJS = `const tab = %s, s = bf.snapshot({tab});
const m = s.match(/\[checkbox: ([^\]]*(human|robot)[^\]]*)\]\((e\d+(?:\.e\d+)+)\)/i);
if (!m) return '';
bf.click({tab, ref: m[3]});
return m[1];`

// captureJS reads what an observation keeps, and runs a challenge's check when it has one. It runs in
// browserfriend's isolated world, where the page's scripts can't see it.
func captureJS(checkJS string) string {
	checkCall := "null"
	if checkJS != "" {
		checkCall = "(() => { try { return (() => { " + checkJS + " })(); } catch (e) { return {pass: false, detail: String(e)}; } })()"
	}

	return `const nav = performance.getEntriesByType('navigation')[0];
const src = [...document.scripts].map(s => s.src).join(' ') + ' ' + [...document.querySelectorAll('iframe')].map(f => f.src).join(' ');
const cookies = document.cookie;
const seen = [];
const has = (name, re, text) => { if (re.test(text)) seen.push(name); };
` + vendorJS + `
return {url: location.href, title: document.title, text: document.body ? document.body.innerText.slice(0, 20000) : '',
  status: nav ? nav.responseStatus || 0 : 0, vendors: seen, check: ` + checkCall + `};`
}

// vendorJS records bot-protection products by their scripts, frames and readable cookies.
const vendorJS = `has('cloudflare', /challenges\.cloudflare\.com|\/cdn-cgi\/challenge-platform/, src); has('cloudflare', /(^|; )__cf_bm=/, cookies);
has('datadome', /datadome|captcha-delivery\.com/, src); has('datadome', /(^|; )datadome=/, cookies);
has('perimeterx', /perimeterx|px-cdn|px-cloud|pxchk|human-security/, src); has('perimeterx', /(^|; )_px/, cookies);
has('akamai', /(^|; )(_abck|bm_sz|ak_bmsc)=/, cookies);
has('kasada', /ips\.js|kpsdk/i, src); has('kasada', /(^|; )KP_UID/, cookies);
has('queue-it', /queue-it\.net|queueit/i, src); has('queue-it', /(^|; )QueueIT/, cookies);
has('recaptcha', /recaptcha/, src); has('hcaptcha', /hcaptcha\.com/, src); has('turnstile', /turnstile/, src);
has('imperva', /(^|; )(incap_ses|visid_incap|reese84)/, cookies); has('f5-shape', /(^|; )TS01/, cookies);`

// cookieVendors reads every cookie of the browser, those pages can't read too, for the vendors that
// keep theirs there (cf_clearance, _abck, datadome...).
func cookieVendors(ctx context.Context, home string) []string {
	connection, err := connect(ctx, home)
	if err != nil {
		return nil
	}
	defer connection.Close()

	var all struct {
		Cookies []struct {
			Name string `json:"name"`
		} `json:"cookies"`
	}

	if connection.Call(ctx, "Storage.getCookies", nil, &all) != nil {
		return nil
	}

	var seen []string

	for _, c := range all.Cookies {
		switch {
		case c.Name == "cf_clearance" || c.Name == "__cf_bm":
			seen = append(seen, "cloudflare")
		case c.Name == "datadome":
			seen = append(seen, "datadome")
		case strings.HasPrefix(c.Name, "_px"):
			seen = append(seen, "perimeterx")
		case c.Name == "_abck" || c.Name == "bm_sz" || c.Name == "ak_bmsc":
			seen = append(seen, "akamai")
		case strings.HasPrefix(c.Name, "KP_UID"):
			seen = append(seen, "kasada")
		case strings.HasPrefix(c.Name, "QueueIT"):
			seen = append(seen, "queue-it")
		case strings.HasPrefix(c.Name, "incap_ses") || strings.HasPrefix(c.Name, "visid_incap") || c.Name == "reese84":
			seen = append(seen, "imperva")
		}
	}

	return merge(nil, seen)
}

// screenshot saves the visible part of the page at pageURL (the attempt's one tab) as a PNG, over a
// connection of its own. Only Page and Emulation focus are used on it, never Runtime.
func screenshot(ctx context.Context, home, pageURL, file string) error {
	connection, err := connect(ctx, home)
	if err != nil {
		return err
	}
	defer connection.Close()

	var targets struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
		} `json:"targetInfos"`
	}

	if err := connection.Call(ctx, "Target.getTargets", nil, &targets); err != nil {
		return err
	}

	// The page whose address the capture just read; with none, the only page there is. Never another
	// page: a screenshot of the wrong page would mislead the judge.
	id, pages, only := "", 0, ""

	for _, info := range targets.TargetInfos {
		if info.Type != "page" {
			continue
		}

		pages++
		only = info.TargetID

		if info.URL == pageURL {
			id = info.TargetID
		}
	}

	if id == "" && pages == 1 {
		id = only
	}

	if id == "" {
		return fmt.Errorf("no page at %s among %d", pageURL, pages)
	}

	tab, err := connection.Attach(ctx, target.ID(id))
	if err != nil {
		return err
	}
	defer tab.Detach(ctx)

	var shot struct {
		Data string `json:"data"`
	}

	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if err := tab.Call(callCtx, "Page.captureScreenshot", map[string]any{"format": "png"}, &shot); err != nil {
		return err
	}

	return writePNG(file, shot.Data)
}

// writePNG decodes a screenshot's base64 data into file.
func writePNG(file, data string) error {
	png, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return err
	}

	return os.WriteFile(file, png, 0o600)
}

// connect opens a browser-level connection to the attempt's browser. The address is the one
// browserfriend recorded in home/browser-session when it launched the browser, not /json/version:
// Chrome's HTTP endpoint stops answering while some pages are still loading, but the websocket keeps
// working.
func connect(ctx context.Context, home string) (*cdp.Browser, error) {
	data, err := os.ReadFile(filepath.Join(home, "browser-session"))
	if err != nil {
		return nil, err
	}

	// browserfriend moves to another port when the one in settings is taken, so the port is not checked.
	webSocket, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	if !strings.HasPrefix(webSocket, "ws://127.0.0.1:") {
		return nil, fmt.Errorf("no browser recorded in %s", home)
	}

	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	return cdp.Connect(connectCtx, webSocket, &cdp.Tabs{})
}

// run runs a bf program and returns its result's text.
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

func mustJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// merge adds the names in more to names, once each.
func merge(names, more []string) []string {
	for _, name := range more {
		found := false

		for _, have := range names {
			found = found || have == name
		}

		if !found {
			names = append(names, name)
		}
	}

	return names
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}
