package server

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/humanize"
)

var update = flag.Bool("update", false, "rewrite testdata/description.golden")

// What the model sees, the tool's description and every function's help, is pinned: a change to it is a
// change to what the model reads, so it must be deliberate (go test -run Description -update).
func TestDescription(t *testing.T) {
	cs := connect(t, newServer(t, t.TempDir()))
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 {
		t.Fatalf("tools: %v %v", tools, err)
	}
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "bf", Arguments: map[string]any{
		"code": `return ["tabs", "snapshot", "query", "check", "open", "click", "type", "select", "press", "scroll", "back", "wait", "upload", "close", "settings"].map(n => bf.help(n)).join("\n\n")`,
	}})
	if err != nil || res.IsError {
		t.Fatalf("help: %v %v", res, err)
	}
	var help strings.Builder
	for _, c := range res.Content {
		help.WriteString(c.(*mcp.TextContent).Text)
	}
	got := tools.Tools[0].Description + "\n\n" + help.String() + "\n"

	file := filepath.Join("testdata", "description.golden")
	if *update {
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the description changed (go test -run Description -update if meant):\n%s", got)
	}
}

// Page loads on one site wait the site gap between them, the captcha gap once the site showed one;
// other sites, and www. or not, are told apart by host.
func TestPace(t *testing.T) {
	s := newServer(t, t.TempDir())
	s.set.SiteGap = humanize.Range{80, 80} // low = high: exactly that
	s.set.CaptchaGap = humanize.Range{60000, 60000}
	ctx := t.Context()

	took := func(u string) time.Duration {
		t.Helper()
		start := time.Now()
		if err := s.pace(ctx, u); err != nil {
			t.Fatal(err)
		}
		return time.Since(start)
	}
	if d := took("https://a.test/1"); d > 40*time.Millisecond {
		t.Errorf("first load on a site waited %v", d)
	}
	if d := took("https://www.a.test/2"); d < 60*time.Millisecond {
		t.Errorf("second load on the site waited only %v", d)
	}
	if d := took("https://b.test/"); d > 40*time.Millisecond {
		t.Errorf("another site waited %v", d)
	}

	s.sawCaptcha("https://b.test/challenge")
	took("https://b.test/") // b's gap so far was the site gap; from here on it is the captcha gap
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := s.pace(short, "https://b.test/"); err != context.DeadlineExceeded {
		t.Errorf("after a captcha: %v, want the wait to outlast the call", err)
	}
}

func TestSiteOf(t *testing.T) {
	for u, want := range map[string]string{
		"https://www.example.com/a?b": "example.com",
		"http://example.com:8080/":    "example.com",
		"https://sub.example.com":     "sub.example.com",
		"::not a url":                 "",
	} {
		if got := siteOf(u); got != want {
			t.Errorf("siteOf(%q) = %q, want %q", u, got, want)
		}
	}
}

// Notes go out with the next result, once.
func TestEvents(t *testing.T) {
	s := newServer(t, t.TempDir())
	s.note("%s: one", "t1")
	s.note("two")
	if got := fmt.Sprint(s.events()); got != "[t1: one two]" {
		t.Errorf("events: %s", got)
	}
	if got := s.events(); got != nil {
		t.Errorf("events again: %v", got)
	}
}

// The browser's config is the home's profile and the settings; a port the browser moved to is kept for
// the session and in settings.json.
func TestConfig(t *testing.T) {
	home := t.TempDir()
	s := newServer(t, home)
	c := s.config()
	if c.ProfileDir != filepath.Join(home, "profile") || c.Port != 9230 || c.Browser != "chrome" {
		t.Fatalf("config: %+v", c)
	}
	if err := c.SavePort(9333); err != nil {
		t.Fatal(err)
	}
	if s.config().Port != 9333 {
		t.Error("the session kept the old port")
	}
	if set, err := load(home); err != nil || set.Browser.Port != 9333 {
		t.Errorf("settings.json: %v %v", set.Browser.Port, err)
	}
}

func TestNewRefusesBadSettings(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"guard": "maybe"}`), 0o600)
	if _, err := New(Options{Home: home}); err == nil || !strings.Contains(err.Error(), "guard is") {
		t.Errorf("New: %v", err)
	}
}

// Tabs by id: the current one when none is named, an id that is not open, and two tabs at once. A
// whole flow runs in one program, and the server is one MCP tool.
func TestTabsInChrome(t *testing.T) {
	t.Parallel()
	s, site := start(t)
	has(t, "no tab yet", s.code(`return bf.snapshot()`, true), "no tab is open: open a page first")
	has(t, "open", s.fn("open", map[string]any{"url": site}, false), `"tab":"t1"`)
	has(t, "second tab", s.fn("open", map[string]any{"url": site + "/next"}, false), `"tab":"t2"`, `"title":"Next"`)
	has(t, "current", s.code(`return bf.query({js: "return document.title"})`, false), "Next")
	has(t, "named", s.code(`return bf.query({js: "return document.title", tab: "t1"})`, false), "Shop")
	has(t, "now current", s.code(`return bf.query({js: "return document.title"})`, false), "Shop")
	has(t, "open in a tab", s.fn("open", map[string]any{"url": site + "/next", "tab": "t1"}, false), `"tab":"t1"`, `"title":"Next"`)
	has(t, "unknown", s.code(`return bf.snapshot({tab: "t9"})`, true), "there is no tab t9: tabs() lists the open ones")

	tools, err := s.cs.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 {
		t.Fatalf("tools: %v %v", tools, err)
	}
	out := s.code(`bf.open({url: `+fmt.Sprintf("%q", site)+`}); const ref = /\[Next page\]\((e\d+)\)/.exec(bf.snapshot())[1]; bf.click({ref}); return bf.snapshot()`, false)
	has(t, "one program", out, "Second page")
}
