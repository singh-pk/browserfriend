package cdp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"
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
	// handle answers a command; ok false falls back to defaultReply.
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
		f.mu.Unlock()
		r, ok := reply{}, false
		if f.handle != nil {
			r, ok = f.handle(m)
		}
		if !ok {
			r = defaultReply(m)
		}
		if r.drop {
			continue
		}
		answer := func() {
			out := map[string]any{"id": m.ID}
			if m.SessionID != "" {
				out["sessionId"] = m.SessionID
			}
			if r.err != "" {
				out["error"] = map[string]any{"code": -32000, "message": r.err}
			} else if r.result != nil {
				out["result"] = r.result
			} else {
				out["result"] = map[string]any{}
			}
			f.send(out)
			if r.after != nil {
				r.after()
			}
		}
		if r.delay > 0 {
			go func() { time.Sleep(r.delay); answer() }()
		} else {
			answer()
		}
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
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeMsg
	for _, m := range f.msgs {
		if m.Method == method {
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
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if c := f.calls(method); len(c) >= n {
			return c
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.t.Fatalf("waited for %d %s, got %v", n, method, f.methods())
	return nil
}
