package browserfriend

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/codemode"
	"github.com/singh-pk/browserfriend/humanize"
	"github.com/singh-pk/browserfriend/mcptool"
)

var update = flag.Bool("update", false, "rewrite testdata/description.golden")

// What the model sees, the tool's description and every function's help, is pinned with every feature
// on: a change to it is a change to what the model reads, so it must be deliberate (go test -run
// Description -update).
func TestDescription(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"features": {"session": true, "network": true, "console": true, "capture": true}}`), 0o600)
	client := connect(t, newServer(t, home))

	tools, err := client.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 {
		t.Fatalf("tools: %v %v", tools, err)
	}

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "bf", Arguments: map[string]any{
		"code": `return ["tabs", "snapshot", "query", "check", "open", "click", "type", "select", "press", "scroll", "back", "wait", "upload", "close", "settings", "park", "finish", "requests", "body", "console", "screenshot", "record", "captures"].map(n => bf.help(n)).join("\n\n")`,
	}})
	if err != nil || result.IsError {
		t.Fatalf("help: %v %v", result, err)
	}

	var help strings.Builder
	for _, content := range result.Content {
		help.WriteString(content.(*mcp.TextContent).Text)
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

// Every feature but session is on by default, and one that is off has no functions in the description.
func TestFeatures(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		settings string
		on, off  []string
	}{
		"default":    {`{}`, []string{"requests", "body", "console", "screenshot", "record"}, []string{"park", "finish"}},
		"turned off": {`{"features": {"network": false, "console": false, "capture": false}}`, nil, []string{"park", "finish", "requests", "body", "console", "screenshot", "record"}},
		"one off":    {`{"features": {"capture": false}}`, []string{"requests", "console"}, []string{"screenshot", "record"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			os.WriteFile(filepath.Join(home, "settings.json"), []byte(test.settings), 0o600)

			tools, err := connect(t, newServer(t, home)).ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}

			listed := func(name string) bool { return strings.Contains(tools.Tools[0].Description, "\n"+name+"(") }

			for _, name := range test.on {
				if !listed(name) {
					t.Errorf("%s is not in the description", name)
				}
			}

			for _, name := range test.off {
				if listed(name) {
					t.Errorf("%s is in the description with its feature off", name)
				}
			}
		})
	}
}

// Page loads on one site wait the site gap between them, the captcha gap once the site showed one;
// other sites, and www. or not, are told apart by host. Each load books its turn on the home's pacing
// file, which a slow disk can take tens of milliseconds to write, so the test checks the turns each load
// is given rather than timing them.
func TestPace(t *testing.T) {
	server := newServer(t, t.TempDir())
	server.sessionSettings.SiteGap = humanize.Range{10000, 10000} // low = high: exactly that
	server.sessionSettings.CaptchaGap = humanize.Range{60000, 60000}

	first := server.due("https://a.test/1")
	if first.After(time.Now()) {
		t.Errorf("first load on a site waits until %v", time.Until(first))
	}

	if gap := server.due("https://www.a.test/2").Sub(first); gap != 10*time.Second {
		t.Errorf("second load on the site comes %v after the first, want the site gap of 10s", gap)
	}

	if other := server.due("https://b.test/"); other.After(time.Now()) {
		t.Errorf("another site waits %v", time.Until(other))
	}

	server.sawCaptcha("https://b.test/challenge")
	server.due("https://b.test/") // b's gap so far was the site gap; from here on it is the captcha gap

	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	if err := server.pace(short, "https://b.test/"); err != context.DeadlineExceeded {
		t.Errorf("after a captcha: %v, want the wait to outlast the call", err)
	}
}

func TestSiteOf(t *testing.T) {
	for address, want := range map[string]string{
		"https://www.example.com/a?b": "example.com",
		"http://example.com:8080/":    "example.com",
		"https://sub.example.com":     "sub.example.com",
		"::not a url":                 "",
	} {
		if got := siteOf(address); got != want {
			t.Errorf("siteOf(%q) = %q, want %q", address, got, want)
		}
	}
}

// Notes go out with the next result, once.
func TestEvents(t *testing.T) {
	server := newServer(t, t.TempDir())
	server.note("%s: one", "t1")
	server.note("two")

	if got := fmt.Sprint(server.events()); got != "[t1: one two]" {
		t.Errorf("events: %s", got)
	}

	if got := server.events(); got != nil {
		t.Errorf("events again: %v", got)
	}
}

// The browser's config is the home's profile and the settings; a port the browser moved to is kept for
// the session and in settings.json.
func TestConfig(t *testing.T) {
	home := t.TempDir()
	server := newServer(t, home)

	config := server.browserConfig()
	if config.ProfileDir != filepath.Join(home, "profile") || config.Port != 9230 || config.Browser != "chrome" {
		t.Fatalf("config: %+v", config)
	}

	if err := config.SavePort(9333); err != nil {
		t.Fatal(err)
	}

	if server.browserConfig().Port != 9333 {
		t.Error("the session kept the old port")
	}

	if settings, err := load(home); err != nil || settings.Browser.Port != 9333 {
		t.Errorf("settings.json: %v %v", settings.Browser.Port, err)
	}
}

// Options.Browser replaces the browser in the home folder, Console following the console feature: a
// session with it reads a page in that browser and leaves the home folder without a profile. Its port is
// taken, so the browser moves; the session's later calls follow the port SavePort saved, and closing the
// browser closes it there. Run with BF_CDP_TEST=1.
func TestBrowserOptionInChrome(t *testing.T) {
	browsertest.Require(t)

	home, elsewhere := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"timing": {"pace": 0}, "features": {"console": true}}`), 0o600)

	taken, err := net.Listen("tcp", "127.0.0.1:0") // another program on the port, answering nothing
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()

	go func() {
		for {
			connection, err := taken.Accept()
			if err != nil {
				return
			}

			defer connection.Close()
		}
	}()

	takenPort := taken.Addr().(*net.TCPAddr).Port

	var mutex sync.Mutex // the embedding program's saved settings

	given := browser.Config{
		ProfileDir: filepath.Join(elsewhere, "profile"), SessionFile: filepath.Join(elsewhere, "session"), Port: takenPort,
		Executable: browsertest.FakeBrowser(t),
	}
	given.SavePort = func(port int) error {
		mutex.Lock()
		given.Port = port
		mutex.Unlock()

		return nil
	}
	current := func() browser.Config {
		mutex.Lock()
		defer mutex.Unlock()

		return given
	}

	executable, _ := os.Executable()

	server, err := New(Options{Home: home, Worker: codemode.Command(executable, "test"), Browser: current})
	if err != nil {
		t.Fatal(err)
	}

	config := server.browserConfig()
	if config.ProfileDir != given.ProfileDir || config.SessionFile != given.SessionFile || config.Port != takenPort || !config.Console {
		t.Fatalf("config: %+v", config)
	}

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Elsewhere</title><p>Read</p>`)
	}))
	defer site.Close()

	session := &session{t, connect(t, server), server}

	if text := session.code(`bf.open({url: "`+site.URL+`"}); return bf.snapshot()`, false); !strings.Contains(text, "Read") {
		t.Fatalf("snapshot: %s", text)
	}

	if _, err := os.Stat(filepath.Join(given.ProfileDir, "Default")); err != nil {
		t.Errorf("no profile where Options.Browser put it: %v", err)
	}

	if _, err := os.Stat(filepath.Join(home, "profile")); !os.IsNotExist(err) {
		t.Errorf("the home folder has a profile: %v", err)
	}

	moved := server.browserConfig()
	if moved.Port == takenPort || browser.WebSocketURL(moved) == "" {
		t.Fatalf("the session did not follow the move off port %d: %+v", takenPort, moved)
	}

	server.Close()

	if err := browser.Close(server.browserConfig()); err != nil || browser.WebSocketURL(moved) != "" {
		t.Errorf("close on the moved port: %v", err)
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
	session, site := start(t)
	has(t, "no tab yet", session.code(`return bf.snapshot()`, true), "no tab is open: open a page first")
	has(t, "open", session.function("open", map[string]any{"url": site}, false), `"tab":"t1"`)
	has(t, "second tab", session.function("open", map[string]any{"url": site + "/next"}, false), `"tab":"t2"`, `"title":"Next"`)
	has(t, "current", session.code(`return bf.query({js: "return document.title"})`, false), "Next")
	has(t, "named", session.code(`return bf.query({js: "return document.title", tab: "t1"})`, false), "Shop")
	has(t, "now current", session.code(`return bf.query({js: "return document.title"})`, false), "Shop")
	has(t, "open in a tab", session.function("open", map[string]any{"url": site + "/next", "tab": "t1"}, false), `"tab":"t1"`, `"title":"Next"`)
	has(t, "unknown", session.code(`return bf.snapshot({tab: "t9"})`, true), "there is no tab t9: tabs() lists the open ones")

	tools, err := session.client.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 {
		t.Fatalf("tools: %v %v", tools, err)
	}

	out := session.code(`bf.open({url: `+fmt.Sprintf("%q", site)+`}); const ref = /\[Next page\]\((e\d+)\)/.exec(bf.snapshot())[1]; bf.click({ref}); return bf.snapshot()`, false)
	has(t, "one program", out, "Second page")
}

// A project adds every browserfriend function to its own tool, next to its own functions: one program
// calls both, on the project's global.
func TestAddToAProjectsTool(t *testing.T) {
	session := newServer(t, t.TempDir())

	config := session.Config("app")
	config.Intro = "A project's tool. " + config.Intro
	tool := mcptool.New(config)
	session.AddTo(tool)
	mcptool.Add(tool, mcptool.Func{Name: "greet", Summary: "Says hello.", Schema: mcptool.Object{"type": "object"}},
		func(ctx context.Context, in struct{}) (any, error) { return "hello", nil })

	result := tool.RunProgram(t.Context(), `return [app.greet({}), app.tabs()]`)
	if text := result.Content[0].(*mcp.TextContent).Text; result.IsError || text != `["hello",[]]` {
		t.Errorf("program: %s", text)
	}

	help, err := tool.Help("open")
	if err != nil || !strings.Contains(config.Intro, "app.batch(") || strings.Contains(config.Intro, "bf.") || help == "" {
		t.Errorf("intro %q, help %q %v", config.Intro, help, err)
	}
}

// Functions gives a project's own tool every function the features turn on, the acts marked, each
// run on its JSON arguments.
func TestFunctionsForAProjectsOwnTool(t *testing.T) {
	session := newServer(t, t.TempDir())

	acts := map[string]bool{}
	byName := map[string]Function{}

	for _, function := range session.Functions() {
		byName[function.Name] = function
		acts[function.Name] = function.Act
	}

	if !acts["open"] || !acts["click"] || acts["snapshot"] || acts["settings"] {
		t.Errorf("acts %v", acts)
	}

	if _, ok := byName["park"]; ok {
		t.Error("park listed with features.session off")
	}

	tabs, err := byName["tabs"].Run(t.Context(), nil)
	if err != nil || fmt.Sprint(tabs) != "[]" {
		t.Errorf("tabs: %v, %v", tabs, err)
	}

	if _, err := byName["open"].Run(t.Context(), json.RawMessage(`{"url": 7}`)); err == nil || !strings.HasPrefix(err.Error(), "arguments for open: ") {
		t.Errorf("bad arguments: %v", err)
	}
}

// A call that comes while closeUnused closes the browser waits for the close, then starts it again.
func TestCallDuringUnusedCloseInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t)
	session.function("open", map[string]any{"url": site}, false)
	session.function("close", map[string]any{"tab": "t1"}, false)

	server := session.server
	closing := make(chan struct{})

	server.mutex.Lock()
	server.closing = closing
	server.mutex.Unlock()

	connected := make(chan error, 1)

	go func() {
		_, err := server.browser(t.Context())
		connected <- err
	}()

	select {
	case err := <-connected:
		t.Fatalf("the call went on while the browser was closing: %v", err)
	case <-time.After(500 * time.Millisecond):
	}

	config := server.browserConfig()
	if err := browser.Close(config); err != nil {
		t.Fatal(err)
	}

	server.mutex.Lock()
	server.closing = nil
	server.mutex.Unlock()
	close(closing)

	if err := <-connected; err != nil {
		t.Fatal(err)
	}

	if browser.WebSocketURL(config) == "" {
		t.Fatal("the call did not start the browser again")
	}

	has(t, "after", session.function("open", map[string]any{"url": site + "/next"}, false), `"tab":"t2"`)
}
