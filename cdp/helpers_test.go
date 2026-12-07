package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/singh-pk/browserfriend/internal/proc/proctest"
)

// fakeChrome is a DevTools websocket endpoint that answers commands from a script, so the session
// layer can be tested without a browser.
type fakeChrome struct {
	t    *testing.T
	srv  *httptest.Server
	ws   string // websocket URL to Connect to
	mu   sync.Mutex
	wmu  sync.Mutex
	conn *websocket.Conn
	msgs []fakeMsg
	// handle answers a command; ok false falls back to defaultReply. Change it with setHandle once the
	// fake serves.
	handle func(m fakeMsg) (r reply, ok bool)
}

type fakeMsg struct {
	ID        int64          `json:"id"`
	SessionID string         `json:"sessionId"`
	Method    string         `json:"method"`
	Params    map[string]any `json:"params"`
}

type reply struct {
	result any
	err    string        // a protocol error message
	drop   bool          // never answer
	delay  time.Duration // answer later (other commands are answered meanwhile)
	after  func()        // runs once the answer is sent
}

func newFake(t *testing.T, handle func(fakeMsg) (reply, bool)) *fakeChrome {
	t.Helper()
	f := &fakeChrome{t: t, handle: handle}
	f.srv = httptest.NewServer(websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler:   f.serve,
	})
	t.Cleanup(f.srv.Close)
	f.ws = "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/devtools/browser/fake"
	return f
}

// refuse answers method with a protocol error.
func refuse(method, msg string) func(fakeMsg) (reply, bool) {
	return func(m fakeMsg) (reply, bool) { return reply{err: msg}, m.Method == method }
}

// setHandle replaces the script while the connection is live.
func (f *fakeChrome) setHandle(h func(fakeMsg) (reply, bool)) {
	f.mu.Lock()
	f.handle = h
	f.mu.Unlock()
}

func (f *fakeChrome) serve(ws *websocket.Conn) {
	f.mu.Lock()
	f.conn = ws
	f.mu.Unlock()
	for {
		var data string
		if err := websocket.Message.Receive(ws, &data); err != nil {
			return
		}
		var m fakeMsg
		if err := json.Unmarshal([]byte(data), &m); err != nil {
			f.t.Errorf("fake chrome: bad message %q: %v", data, err)
			continue
		}
		f.mu.Lock()
		f.msgs = append(f.msgs, m)
		handle := f.handle
		f.mu.Unlock()
		r, ok := reply{}, false
		if handle != nil {
			r, ok = handle(m)
		}
		if !ok {
			r = defaultReply(m)
		}
		if r.drop {
			continue
		}
		if r.delay > 0 {
			go func() { time.Sleep(r.delay); f.answer(m, r) }()
		} else {
			f.answer(m, r)
		}
	}
}

func (f *fakeChrome) answer(m fakeMsg, r reply) {
	out := map[string]any{"id": m.ID}
	if m.SessionID != "" {
		out["sessionId"] = m.SessionID
	}
	switch {
	case r.err != "":
		out["error"] = map[string]any{"code": -32000, "message": r.err}
	case r.result != nil:
		out["result"] = r.result
	default:
		out["result"] = map[string]any{}
	}
	f.send(out)
	if r.after != nil {
		r.after()
	}
}

func defaultReply(m fakeMsg) reply {
	switch m.Method {
	case "Target.createTarget":
		return reply{result: map[string]any{"targetId": "T1"}}
	case "Target.attachToTarget":
		return reply{result: map[string]any{"sessionId": "S1"}}
	case "Page.getFrameTree":
		return reply{result: map[string]any{"frameTree": map[string]any{"frame": map[string]any{"id": "F1"}}}}
	case "Page.createIsolatedWorld":
		return reply{result: map[string]any{"executionContextId": 7}}
	case "Runtime.evaluate":
		return reply{result: map[string]any{"result": map[string]any{"type": "string", "value": "ok"}}}
	}
	return reply{}
}

// evaluated answers Runtime.evaluate with value.
func evaluated(value any) reply {
	return reply{result: map[string]any{"result": map[string]any{"type": "string", "value": value}}}
}

func (f *fakeChrome) send(v any) {
	b, _ := json.Marshal(v)
	f.mu.Lock()
	c := f.conn
	f.mu.Unlock()
	f.wmu.Lock()
	defer f.wmu.Unlock()
	websocket.Message.Send(c, string(b))
}

// event sends a protocol event on a tab's session.
func (f *fakeChrome) event(session, method string, params any) {
	f.send(map[string]any{"method": method, "sessionId": session, "params": params})
}

func (f *fakeChrome) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.conn.Close()
}

// calls returns the commands received for method.
func (f *fakeChrome) calls(method string) []fakeMsg {
	return f.matching(func(m string) bool { return m == method })
}

// inputs returns the Input.* commands received.
func (f *fakeChrome) inputs() []fakeMsg {
	return f.matching(func(m string) bool { return strings.HasPrefix(m, "Input.") })
}

func (f *fakeChrome) matching(match func(method string) bool) []fakeMsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeMsg
	for _, m := range f.msgs {
		if match(m.Method) {
			out = append(out, m)
		}
	}
	return out
}

func (f *fakeChrome) methods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.msgs {
		out = append(out, m.Method)
	}
	return out
}

// waitFor waits until n commands for method have arrived.
func (f *fakeChrome) waitFor(method string, n int) []fakeMsg {
	f.t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if c := f.calls(method); len(c) >= n {
			return c
		}
	}
	f.t.Fatalf("waited for %d %s, got %v", n, method, f.methods())
	return nil
}

// waitForConn makes sure the server side has the connection (Connect returns before serve runs).
func (f *fakeChrome) waitForConn(t *testing.T, b *Browser) {
	t.Helper()
	if err := b.Call(ctxT(t), "Test.hello", nil, nil); err != nil {
		t.Fatal(err)
	}
}

// pageWorld is a fake browser that creates numbered targets (T1, T2...) and lists the ones not closed,
// with the person's own tab USER. gone closes a tab as the person would, by hand.
func pageWorld(t *testing.T) (f *fakeChrome, gone func(id string)) {
	t.Helper()
	var mu sync.Mutex
	n, open := 0, map[string]bool{}
	f = newFake(t, func(m fakeMsg) (reply, bool) {
		mu.Lock()
		defer mu.Unlock()
		switch m.Method {
		case "Target.createTarget":
			n++
			id := fmt.Sprintf("T%d", n)
			open[id] = true
			return reply{result: map[string]any{"targetId": id}}, true
		case "Target.attachToTarget":
			return reply{result: map[string]any{"sessionId": "S" + m.Params["targetId"].(string)}}, true
		case "Target.closeTarget":
			delete(open, m.Params["targetId"].(string))
			return reply{result: map[string]any{}}, true
		case "Target.getTargets":
			infos := []any{map[string]any{"targetId": "USER", "type": "page"}} // the person's own tab
			for id := range open {
				infos = append(infos, map[string]any{"targetId": id, "type": "page"})
			}
			return reply{result: map[string]any{"targetInfos": infos}}, true
		}
		return reply{}, false
	})
	gone = func(id string) {
		mu.Lock()
		delete(open, id)
		mu.Unlock()
	}
	return f, gone
}

// connect connects to f with a registry of its own; the connection closes when the test ends.
func connect(t *testing.T, f *fakeChrome) *Browser {
	t.Helper()
	return connectWith(t, f, &Tabs{})
}

func connectWith(t *testing.T, f *fakeChrome, tabs *Tabs) *Browser {
	t.Helper()
	b, err := Connect(context.Background(), f.ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// fast is a timing with no pauses, for tests that only look at what is sent.
var fast = Timing{Pace: 0, InputAckMs: 8000}

// newTab connects to f and opens a background tab (T1 on session S1), with input at full speed.
func newTab(t *testing.T, f *fakeChrome) (*Browser, *Tab) {
	t.Helper()
	b := connect(t, f)
	b.SetTiming(fast)
	tab, err := b.NewTab(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	return b, tab
}

// ctxT is a context that ends 5 s from now or with the test.
func ctxT(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// findChrome finds a Chrome to test against: $BF_CHROME, else the usual install places.
func findChrome() string {
	if p := os.Getenv("BF_CHROME"); p != "" {
		return p
	}
	for _, p := range []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("chrome"); err == nil {
		return p
	}
	return ""
}

// headless starts a throwaway headless Chrome (temporary profile, free port) and connects to it. It
// runs only with BF_CDP_TEST=1. (browsertest does the same for other packages, but it imports browser,
// which imports this package.)
func headless(t *testing.T) *Browser {
	t.Helper()
	if os.Getenv("BF_CDP_TEST") != "1" {
		t.Skip("set BF_CDP_TEST=1 to run against a throwaway headless Chrome")
	}
	exe := findChrome()
	if exe == "" {
		t.Skip("no Chrome found")
	}
	// Port 0: Chrome picks a free port and says which on stderr ("DevTools listening on ws://..."), so
	// nothing polls.
	dir := t.TempDir()
	cmd := exec.Command(exe, "--headless=new", "--remote-debugging-port=0", "--user-data-dir="+dir, "--no-first-run", "--no-default-browser-check", "about:blank")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := proctest.Start(t, cmd, dir); err != nil {
		t.Fatal(err)
	}
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if _, ws, ok := strings.Cut(sc.Text(), "DevTools listening on "); ok {
				ready <- strings.TrimSpace(ws)
				break
			}
		}
		close(ready)
		io.Copy(io.Discard, stderr) // keep draining so Chrome never blocks on a full pipe
	}()
	ws, ok := <-ready // Chrome either prints the line or exits, which closes the pipe
	if !ok {
		t.Fatal("headless Chrome exited before its debugging port opened")
	}
	b, err := Connect(context.Background(), ws, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// chromeTab opens a foreground tab in a real headless Chrome, closed when the test ends, and a context
// for the test's work in it.
func chromeTab(t *testing.T) (*Browser, *Tab, context.Context) {
	t.Helper()
	b := headless(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	tab, err := b.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tab.Close(ctx) })
	return b, tab, ctx
}
