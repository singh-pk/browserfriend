package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/singh-pk/browserfriend/cdp"
)

// fakeBrowser answers /json/version like Chrome's debugging port, and (when evals is set) speaks
// just enough DevTools protocol on its websocket for CheckAt.
type fakeBrowser struct {
	srv     *httptest.Server
	port    int
	ws      string // webSocketDebuggerUrl it reports
	version string
	status  int
	evals   func(expr string) any // Runtime.evaluate result value
	pages   map[string]string     // page tabs Target.getTargets lists (id -> URL)
	created int                   // pages Target.createTarget made, named T1, T2, ...

	mu      sync.Mutex
	methods []string
	params  []map[string]any
	closed  atomic.Bool // Browser.close was called: the port stops answering
	hung    bool        // Browser.close is acknowledged but the browser keeps running
}

func unstartedFakeBrowser(t *testing.T) *fakeBrowser {
	t.Helper()
	f := &fakeBrowser{version: "Chrome/142.0.0.0", status: 200}
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		if f.closed.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(f.status)
		json.NewEncoder(w).Encode(map[string]string{"Browser": f.version, "webSocketDebuggerUrl": f.ws})
	})
	mux.Handle("/devtools/browser/", websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler:   f.serveWS,
	})
	f.srv = httptest.NewUnstartedServer(mux)
	f.srv.Listener.Close()
	return f
}

// newFakeBrowser starts a fake browser on a port of its own.
func newFakeBrowser(t *testing.T) *fakeBrowser {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := unstartedFakeBrowser(t)
	f.serve(t, ln)
	return f
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// serve makes the fake browser answer on ln.
func (f *fakeBrowser) serve(t *testing.T, ln net.Listener) {
	f.port = ln.Addr().(*net.TCPAddr).Port
	f.ws = "ws://127.0.0.1:" + itoa(f.port) + "/devtools/browser/0b6c1f2e-1234"
	f.srv.Listener = ln
	f.srv.Start()
	t.Cleanup(f.srv.Close)
}

func (f *fakeBrowser) serveWS(ws *websocket.Conn) {
	for {
		var data string
		if websocket.Message.Receive(ws, &data) != nil {
			return
		}
		var m struct {
			ID        int64          `json:"id"`
			SessionID string         `json:"sessionId"`
			Method    string         `json:"method"`
			Params    map[string]any `json:"params"`
		}
		json.Unmarshal([]byte(data), &m)
		f.mu.Lock()
		f.methods = append(f.methods, m.Method)
		f.params = append(f.params, m.Params)
		f.mu.Unlock()
		res := map[string]any{}
		switch m.Method {
		case "Target.createTarget": // a new page; closeTarget leaves it listed, as Chrome can for a moment
			f.mu.Lock()
			f.created++
			id := "T" + itoa(f.created)
			if f.pages == nil {
				f.pages = map[string]string{}
			}
			u, _ := m.Params["url"].(string)
			f.pages[id] = u
			f.mu.Unlock()
			res["targetId"] = id
		case "Target.attachToTarget":
			id, _ := m.Params["targetId"].(string)
			res["sessionId"] = "S-" + id
		case "Page.getFrameTree":
			res["frameTree"] = map[string]any{"frame": map[string]any{"id": "F1"}}
		case "Page.createIsolatedWorld":
			res["executionContextId"] = 3
		case "Browser.close":
			if !f.hung {
				f.closed.Store(true)
			}
		case "Target.getTargets":
			infos := []any{}
			f.mu.Lock()
			for id, u := range f.pages {
				infos = append(infos, map[string]any{"targetId": id, "type": "page", "url": u})
			}
			f.mu.Unlock()
			res["targetInfos"] = infos
		case "Runtime.evaluate":
			expr, _ := m.Params["expression"].(string)
			res["result"] = map[string]any{"type": "string", "value": f.evals(expr)}
		}
		b, _ := json.Marshal(map[string]any{"id": m.ID, "sessionId": m.SessionID, "result": res})
		websocket.Message.Send(ws, string(b))
	}
}

// config is c pointed at the fake's port, with an installed browser that does not exist.
func (f *fakeBrowser) config(c Config) Config {
	c.Port = f.port
	c.Browser = "no-such-browser"
	return c
}

// tempConfig is a new session for this test: its profile and session file in a folder of its own.
func tempConfig(t *testing.T) Config {
	t.Helper()
	home := t.TempDir()
	return Config{
		Name:        "the test browser",
		ProfileDir:  filepath.Join(home, "chrome-profile"),
		SessionFile: filepath.Join(home, "browser-session"),
		Port:        9333,
		SavePort:    func(int) error { return nil },
	}
}

func TestURL(t *testing.T) {
	t.Parallel()
	if got := URL(Config{Port: 9333}); got != "http://127.0.0.1:9333" {
		t.Errorf("URL %s", got)
	}
}

func TestFind(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := filepath.Join(dir, "chrome")
	os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755)
	c := Config{Executable: exe, Browser: "chrome"}
	if got := Find(c); got != exe {
		t.Errorf("an existing configured executable wins: %q", got)
	}
	c = Config{Executable: filepath.Join(dir, "missing"), Browser: "no-such-browser"}
	if got := Find(c); got != "" {
		t.Errorf("unknown browser with a missing executable: %q", got)
	}
	for _, name := range []string{"chrome", "edge", "brave", "chromium"} {
		if _, ok := candidates()[name]; !ok {
			t.Errorf("no install locations for %s", name)
		}
	}
	if (Config{}).browserKind() != "chrome" {
		t.Error("no browser named: chrome")
	}
}

func TestIsRunning(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(Config{})
	r := IsRunning(c)
	if !r.Running || r.Version != "Chrome/142.0.0.0" || r.ws != f.ws || WSURL(c) != f.ws {
		t.Errorf("running browser: %+v", r)
	}
	f.status = 500
	if IsRunning(c).Running {
		t.Error("a 500 is not a browser")
	}
	gone := Config{Port: closedPort(t)}
	if r := IsRunning(gone); r.Running || WSURL(gone) != "" {
		t.Errorf("nothing on the port: %+v", r)
	}
}

func TestOwned(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	sess, dir := c.SessionFile, c.ProfileDir

	if Owned(c) {
		t.Error("unrecorded browser owned")
	}

	recordSession(c, "")
	if exists(sess) {
		t.Error("an empty debugging address must not be recorded")
	}
	recordSession(c, f.ws)
	if !Owned(c) {
		t.Error("recorded session not owned")
	}

	// A stale record does not count, but Chrome's own DevToolsActivePort in the profile does.
	os.WriteFile(sess, []byte("ws://127.0.0.1:1/devtools/browser/old\n"), 0o600)
	if Owned(c) {
		t.Error("stale session record accepted")
	}
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte(itoa(f.port)+"\n/devtools/browser/0b6c1f2e-1234\n"), 0o600)
	if !Owned(c) {
		t.Error("DevToolsActivePort match refused")
	}
	os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte(itoa(f.port)+"\n/devtools/browser/other\n"), 0o600)
	if Owned(c) {
		t.Error("DevToolsActivePort for another browser accepted")
	}
	os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte(itoa(f.port)+"\n"), 0o600)
	if Owned(c) {
		t.Error("one-line DevToolsActivePort accepted")
	}

	// A browser that reports no debugging address is never ours.
	f.ws = ""
	if Owned(c) {
		t.Error("no websocket owned")
	}
}

// Sessions side by side: each knows only its own browser. A browser recorded by one session is
// someone else's to another, even on the same port.
func TestSessionsSideBySide(t *testing.T) {
	t.Parallel()
	fa, fb := newFakeBrowser(t), newFakeBrowser(t)
	a, b := fa.config(tempConfig(t)), fb.config(tempConfig(t))
	a.Name, b.Name = "the browser for a", "the browser for b"
	recordSession(a, fa.ws)
	recordSession(b, fb.ws)
	if !Owned(a) {
		t.Error("a does not own its browser")
	}
	if !Owned(b) {
		t.Error("b does not own its browser")
	}
	other := b
	other.Port = fa.port // b's session looking at a's port
	if Owned(other) {
		t.Error("b took a's browser for its own")
	}
	if err := Close(other); err == nil || !strings.Contains(err.Error(), "is not the browser for b") || fa.called("Browser.close") {
		t.Errorf("b closed a's browser: %v", err)
	}
	if err := Close(b); err != nil || !fb.called("Browser.close") || fa.called("Browser.close") {
		t.Errorf("closing b: %v", err)
	}
	if readSession(a) != fa.ws {
		t.Error("a's record changed")
	}
}

func TestEnsureWithoutLaunching(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	saved := 0
	c.SavePort = func(port int) error { saved = port; return nil }

	// Someone else's browser on the port is left alone: Ensure would move to another port, and with no
	// browser installed it stops before changing anything.
	if _, err := Ensure(c); err == nil || err.Error() != "could not find no-such-browser: set the browser's executable in settings" || f.called("Target.createTarget") {
		t.Errorf("Ensure beside someone else's browser: %v", err)
	}
	if saved != 0 {
		t.Errorf("port moved although nothing could be launched: %v", saved)
	}

	recordSession(c, f.ws)
	if ws, err := Ensure(c); err != nil || ws != f.ws {
		t.Errorf("Ensure: %q %v", ws, err)
	}

	gone := c
	gone.Port = closedPort(t)
	if _, err := Ensure(gone); err == nil || !strings.Contains(err.Error(), "could not find") {
		t.Errorf("Ensure with no browser: %v", err)
	}
	if exists(c.ProfileDir) {
		t.Error("profile directory made although nothing was started")
	}
}

// EnsureDir may refuse to make the profile folder (its data was deleted): nothing is launched.
func TestEnsureRefusedProfile(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	c.Port = closedPort(t)
	c.Executable = fakeExe(t, `echo "launched" > "$(dirname "$0")/ran"`)
	c.EnsureDir = func(string, os.FileMode) error { return errors.New("the data was deleted") }
	if _, err := Ensure(c); err == nil || !strings.Contains(err.Error(), "the data was deleted") {
		t.Errorf("refused profile: %v", err)
	}
	if exists(filepath.Join(filepath.Dir(c.Executable), "ran")) {
		t.Error("the browser started although its profile was refused")
	}
	// Without EnsureDir, a relative folder is refused rather than made under the working directory.
	if err := (Config{}).ensureDir("relative/dir"); err == nil {
		t.Error("a relative folder was made")
	}
}

func TestCheckAt(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	watched := "false"
	f.evals = func(expr string) any {
		if strings.Contains(expr, "prepareStackTrace") {
			return watched
		}
		return `{"ua":"Mozilla/5.0 (Macintosh) Chrome/142.0.0.0 Safari/537.36","wd":false,"plugins":5,"langs":["en-US"],"chrome":true}`
	}

	c, err := CheckAt(context.Background(), f.ws, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	if !c.OK || c.RuntimeWatched || c.Plugins != 5 || strings.Contains(c.Note, "runtimeEnableLeak") {
		t.Errorf("clean browser: %+v", c)
	}
	f.mu.Lock()
	m := strings.Join(f.methods, " ")
	f.mu.Unlock()
	if !strings.Contains(m, "Target.createTarget") || !strings.Contains(m, "Target.closeTarget") || strings.Contains(m, "Runtime.enable") {
		t.Errorf("protocol use: %s", m)
	}

	watched = "true"
	c, err = CheckAt(context.Background(), f.ws, &cdp.Tabs{})
	if err != nil || !c.RuntimeWatched || !strings.HasPrefix(c.Note, "Another DevTools client") {
		t.Errorf("watched tab: %+v %v", c, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := CheckAt(ctx, f.ws, &cdp.Tabs{}); err == nil {
		t.Error("a context that ends during the wait must fail the check")
	}

	f.evals = func(string) any { return "not json" }
	if _, err := CheckAt(context.Background(), f.ws, &cdp.Tabs{}); err == nil {
		t.Error("unreadable signs must fail")
	}

	if _, err := CheckAt(context.Background(), "ws://127.0.0.1:"+itoa(closedPort(t))+"/devtools/browser/x", &cdp.Tabs{}); err == nil {
		t.Error("no browser must fail")
	}
}

func TestJudgeSignsBadJSON(t *testing.T) {
	t.Parallel()
	if _, err := judgeSigns("{"); err == nil {
		t.Error("bad JSON accepted")
	}
	c, _ := judgeSigns(`{"ua":"Chrome","wd":false,"plugins":3,"langs":[],"chrome":true}`)
	if c.OK || len(c.Problems) != 1 || !strings.Contains(c.Problems[0], "languages") {
		t.Errorf("empty languages: %+v", c)
	}
}

func TestDetach(t *testing.T) {
	t.Parallel()
	cmd := exec.Command("true")
	detach(cmd)
	if cmd.SysProcAttr == nil {
		t.Error("detach set no process attributes")
	}
}

// paramsOf returns the parameters of each method call, in order.
func (f *fakeBrowser) paramsOf(method string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for i, m := range f.methods {
		if m == method {
			out = append(out, f.params[i])
		}
	}
	return out
}

// methodsCalled lists the protocol methods the browser was sent.
func (f *fakeBrowser) methodsCalled() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...)
}
