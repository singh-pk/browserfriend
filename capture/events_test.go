package capture

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/singh-pk/browserfriend/cdp"
)

// fakeTab is a browser speaking just enough DevTools protocol for one capturing tab: it records the
// commands, answers Network.getResponseBody from bodies, and sends the tab events on request.
type fakeTab struct {
	ws     string
	bodies map[string][2]any // requestId -> body, base64Encoded

	mu     sync.Mutex
	calls  []map[string]any // method and params of each command
	conn   *websocket.Conn
	sendMu sync.Mutex
}

func newFakeTab(t *testing.T) *fakeTab {
	t.Helper()
	f := &fakeTab{bodies: map[string][2]any{}}
	srv := httptest.NewServer(websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler:   f.serve,
	})
	t.Cleanup(srv.Close)
	f.ws = "ws" + strings.TrimPrefix(srv.URL, "http") + "/devtools/browser/fake"
	return f
}

func (f *fakeTab) serve(ws *websocket.Conn) {
	f.mu.Lock()
	f.conn = ws
	f.mu.Unlock()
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
		f.calls = append(f.calls, map[string]any{"method": m.Method, "params": m.Params})
		f.mu.Unlock()
		res := map[string]any{}
		switch m.Method {
		case "Target.createTarget":
			res["targetId"] = "T1"
		case "Target.attachToTarget":
			res["sessionId"] = "S1"
		case "Network.getResponseBody":
			id, _ := m.Params["requestId"].(string)
			f.mu.Lock()
			b := f.bodies[id]
			f.mu.Unlock()
			res["body"], res["base64Encoded"] = b[0], b[1]
		}
		f.send(map[string]any{"id": m.ID, "sessionId": m.SessionID, "result": res})
	}
}

func (f *fakeTab) send(msg map[string]any) {
	b, _ := json.Marshal(msg)
	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	f.mu.Lock()
	conn := f.conn
	f.mu.Unlock()
	websocket.Message.Send(conn, string(b))
}

// event sends the tab a network event.
func (f *fakeTab) event(method string, params map[string]any) {
	f.send(map[string]any{"method": method, "sessionId": "S1", "params": params})
}

func (f *fakeTab) callsOf(method string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, c := range f.calls {
		if c["method"] == method {
			p, _ := c["params"].(map[string]any)
			out = append(out, p)
		}
	}
	return out
}

// The capturing tab keeps what the filter accepts and nothing else: a limited or signed-out status
// (401, 429, 999) only for a URL the filter wants, a body only for a JSON response the page fetched
// (XHR or fetch), finished, not failed, and not over the size cap. Bodies sent base64 are decoded. The
// tab opens in a window of its own, without focus, where it takes input while the person works.
func TestCaptureEvents(t *testing.T) {
	t.Parallel()
	f := newFakeTab(t)
	f.bodies["plain"] = [2]any{`{"a":1}`, false}
	f.bodies["b64"] = [2]any{base64.StdEncoding.EncodeToString([]byte(`{"b":2}`)), true}
	f.bodies["bad64"] = [2]any{"%%%not base64", true}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pg, err := OpenTab(ctx, f.ws, func(u string) bool { return strings.Contains(u, "/keep") }, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	if c := f.callsOf("Target.createTarget"); len(c) != 1 || c[0]["newWindow"] != true || c[0]["focus"] != false || c[0]["background"] != nil {
		t.Errorf("tab opened with %v, want a window of its own without focus", c)
	}

	response := func(id, u string, status int, typ, mime string) {
		f.event("Network.responseReceived", map[string]any{"requestId": id, "loaderId": "L", "type": typ,
			"response": map[string]any{"url": u, "status": status, "mimeType": mime, "headers": map[string]any{}}})
	}
	finished := func(id string, size float64) {
		f.event("Network.loadingFinished", map[string]any{"requestId": id, "encodedDataLength": size})
	}
	const mimeJSON, site = "application/json", "https://site.example"
	response("plain", site+"/keep/a", 200, "Fetch", mimeJSON)
	response("b64", site+"/keep/b", 200, "XHR", "application/json; charset=utf-8")
	response("bad64", site+"/keep/c", 200, "XHR", mimeJSON)
	response("unwanted", site+"/other", 200, "Fetch", mimeJSON)
	response("doc", site+"/keep/doc", 200, "Document", mimeJSON)
	response("html", site+"/keep/html", 200, "XHR", "text/html")
	response("failed", site+"/keep/failed", 200, "XHR", mimeJSON)
	response("big", site+"/keep/big", 200, "XHR", mimeJSON)
	for _, s := range []int{401, 429, 999} {
		response("s"+itoa(s), site+"/keep/limited-"+itoa(s), s, "XHR", mimeJSON)
		response("u"+itoa(s), site+"/other-"+itoa(s), s, "XHR", mimeJSON)
	}
	f.event("Network.loadingFailed", map[string]any{"requestId": "failed", "errorText": "net::ERR_ABORTED", "type": "XHR"})
	for _, id := range []string{"plain", "b64", "bad64", "unwanted", "doc", "html", "failed"} {
		finished(id, 100)
	}
	finished("big", maxBody*2+1)

	var got []Captured
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		got = append(got, pg.Drain()...)
		if len(f.callsOf("Network.getResponseBody")) == 3 && len(got) >= 5 {
			break
		}
	}
	time.Sleep(100 * time.Millisecond) // anything wrongly kept arrives too
	got = append(got, pg.Drain()...)
	var lines []string
	for _, c := range got {
		lines = append(lines, c.URL+" "+itoa(c.Status)+" "+string(c.Body))
	}
	slices.Sort(lines)
	want := []string{
		site + "/keep/a 200 {\"a\":1}",
		site + "/keep/b 200 {\"b\":2}",
		site + "/keep/limited-401 401 ",
		site + "/keep/limited-429 429 ",
		site + "/keep/limited-999 999 ",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("captured\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	var asked []string
	for _, p := range f.callsOf("Network.getResponseBody") {
		asked = append(asked, p["requestId"].(string))
	}
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"b64", "bad64", "plain"}) {
		t.Errorf("bodies read for %v", asked)
	}
	if pending := pg.(*cdpPage).pendingCount(); pending != 0 {
		t.Errorf("%d responses left pending", pending)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// pendingCount is how many responses wait for their body.
func (pg *cdpPage) pendingCount() int {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	return len(pg.pending)
}

// Await waits for the first kept response and returns what was kept; it gives up when its ctx ends
// or the page is closed.
func TestAwait(t *testing.T) {
	t.Parallel()
	f := newFakeTab(t)
	f.bodies["r1"] = [2]any{`{"a":1}`, false}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pg, err := OpenTab(ctx, f.ws, func(string) bool { return true }, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if got := pg.Await(short); got != nil {
		t.Fatalf("Await with nothing kept = %v", got)
	}
	go func() {
		f.event("Network.responseReceived", map[string]any{"requestId": "r1", "loaderId": "L", "type": "Fetch",
			"response": map[string]any{"url": "https://site.example/api", "status": 200, "mimeType": "application/json", "headers": map[string]any{}}})
		f.event("Network.loadingFinished", map[string]any{"requestId": "r1", "encodedDataLength": 7})
	}()
	got := pg.Await(ctx)
	if len(got) != 1 || got[0].URL != "https://site.example/api" || string(got[0].Body) != `{"a":1}` {
		t.Fatalf("Await = %+v", got)
	}
	if left := pg.Drain(); len(left) != 0 {
		t.Errorf("Await left %v for Drain", left)
	}
	done := make(chan []Captured)
	go func() { done <- pg.Await(ctx) }()
	pg.Close()
	select {
	case got := <-done:
		if got != nil {
			t.Errorf("Await after Close = %v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Await did not return when the page closed")
	}
}
