package cdp

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/net/websocket"
)

// Connect needs a tab registry and a browser that answers.
func TestConnect(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	if _, err := Connect(ctxT(t), f.ws, nil); err == nil || !strings.Contains(err.Error(), "tab registry") {
		t.Errorf("connected without a tab registry: %v", err)
	}
	b := connect(t, f)
	if b.Timing() != DefaultTiming || b.Closed() {
		t.Errorf("a new connection: timing %+v, closed %v", b.Timing(), b.Closed())
	}
	f.srv.Close()
	if _, err := Connect(ctxT(t), f.ws, &Tabs{}); err == nil {
		t.Error("connected to a closed server")
	}
}

// With BF_CDP_LOG set, the protocol is logged on stderr, each line cut to 300 bytes of valid UTF-8.
// serial: swaps os.Stderr.
func TestConnectLogs(t *testing.T) {
	t.Setenv("BF_CDP_LOG", "1")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = stderr }()
	f := newFake(t, nil)
	b, err := Connect(ctxT(t), f.ws, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("é", 400) // two bytes each: a cut at 300 bytes would split one
	if err := b.Call(ctxT(t), "Test.logged", map[string]any{"text": long}, nil); err != nil {
		t.Fatal(err)
	}
	b.Close()
	<-b.closed
	os.Stderr = stderr
	w.Close()
	raw, _ := io.ReadAll(r)
	out := string(raw)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	found := false
	for _, l := range lines {
		if strings.Contains(l, "Test.logged") {
			found = true
			if len(l) > 320 || !strings.HasSuffix(l, "…") || !utf8.ValidString(l) {
				t.Errorf("logged line not cut to 300 bytes of valid text: %d bytes %q", len(l), l)
			}
		}
	}
	if !found {
		t.Errorf("the call was not logged: %q", out)
	}
}

func TestCallMatchesRepliesByID(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		switch m.Method {
		case "Test.slow":
			return reply{result: map[string]any{"n": 1}, delay: 80 * time.Millisecond}, true
		case "Test.fast":
			return reply{result: map[string]any{"n": 2}}, true
		}
		return reply{}, false
	})
	b := connect(t, f)
	var slow struct {
		N int `json:"n"`
	}
	var slowErr error
	var wg sync.WaitGroup
	wg.Go(func() { slowErr = b.Call(ctxT(t), "Test.slow", map[string]any{"x": 1}, &slow) })
	f.waitFor("Test.slow", 1)
	var fast struct {
		N int `json:"n"`
	}
	if err := b.Call(ctxT(t), "Test.fast", nil, &fast); err != nil || fast.N != 2 {
		t.Fatalf("fast: %v %+v", err, fast)
	}
	wg.Wait()
	if slowErr != nil || slow.N != 1 {
		t.Fatalf("slow: %v %+v (answered out of order, must still match by id)", slowErr, slow)
	}
	s, fa := f.calls("Test.slow")[0], f.calls("Test.fast")[0]
	if s.ID == fa.ID || s.Params["x"] != 1.0 || fa.Params != nil || s.SessionID != "" {
		t.Errorf("messages %+v %+v", s, fa)
	}
	// A nil result target ignores the result.
	if err := b.Call(ctxT(t), "Test.fast", nil, nil); err != nil {
		t.Error(err)
	}
}

func TestCallErrors(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		switch m.Method {
		case "Test.refused":
			return reply{err: "Not allowed"}, true
		case "Test.never":
			return reply{drop: true}, true
		case "Test.odd":
			return reply{result: []any{1}}, true // not the object asked for
		}
		return reply{}, false
	})
	b := connect(t, f)
	if err := b.Call(ctxT(t), "Test.refused", nil, nil); err == nil || err.Error() != "Test.refused: Not allowed (-32000)" {
		t.Errorf("protocol error: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := b.Call(ctx, "Test.never", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("unanswered: %v", err)
	}
	b.mu.Lock()
	n := len(b.pending)
	b.mu.Unlock()
	if n != 0 {
		t.Errorf("%d pending calls left after timeout", n)
	}
	if err := b.Call(ctxT(t), "Test.bad", map[string]any{"c": make(chan int)}, nil); err == nil {
		t.Error("unencodable params accepted")
	}
	var out struct{ N int }
	if err := b.Call(ctxT(t), "Test.odd", nil, &out); err == nil {
		t.Error("a result of the wrong shape decoded")
	}
}

func TestNonTextFramesAreSkipped(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	b := connect(t, f)
	f.waitForConn(t, b)
	f.mu.Lock()
	c := f.conn
	f.mu.Unlock()
	f.wmu.Lock()
	websocket.Message.Send(c, []byte{1, 2, 3}) // a binary frame
	f.wmu.Unlock()
	if err := b.Call(ctxT(t), "Test.ping", nil, nil); err != nil || b.Closed() {
		t.Fatalf("connection must survive a binary frame: %v", err)
	}
}

func TestConnectionClosed(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) { return reply{drop: true}, m.Method == "Test.hang" })
	b := connect(t, f)
	f.waitForConn(t, b)
	if b.Closed() {
		t.Fatal("closed too early")
	}
	errc := make(chan error, 1)
	go func() { errc <- b.Call(context.Background(), "Test.hang", nil, nil) }()
	f.waitFor("Test.hang", 1)
	f.close()
	select {
	case err := <-errc:
		if !errors.Is(err, ErrClosed) {
			t.Errorf("pending call: %v, want ErrClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending call not released when the connection closed")
	}
	<-b.closed
	if !b.Closed() {
		t.Error("Closed() false after close")
	}
	if err := b.Call(ctxT(t), "Test.after", nil, nil); !errors.Is(err, ErrClosed) {
		t.Errorf("call after close: %v", err)
	}
}

// Closing the connection stops routing events to its tabs; the tabs stay open.
func TestBrowserClose(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	b, tab := newTab(t, f)
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	n := len(b.tabs)
	b.mu.Unlock()
	if n != 0 {
		t.Errorf("%d tabs still routed", n)
	}
	if _, ok := tab.events.pop(); ok {
		t.Error("the tab's events were not closed")
	}
	if len(f.calls("Target.closeTarget")) != 0 {
		t.Error("closing the connection closed the tab")
	}
}

func TestQueue(t *testing.T) {
	t.Parallel()
	q := newQueue()
	q.push(event{Method: "a"})
	q.push(event{Method: "b"})
	got := make(chan string, 3)
	go func() {
		for {
			e, ok := q.pop()
			if !ok {
				close(got)
				return
			}
			got <- e.Method
		}
	}()
	if <-got != "a" || <-got != "b" {
		t.Fatal("order")
	}
	q.push(event{Method: "c"})
	if <-got != "c" {
		t.Fatal("pop must wake for a later push")
	}
	q.close()
	if _, ok := <-got; ok {
		t.Fatal("pop must end after close")
	}
	q.push(event{Method: "d"})
	if _, ok := q.pop(); ok {
		t.Error("push after close must be dropped")
	}
}
