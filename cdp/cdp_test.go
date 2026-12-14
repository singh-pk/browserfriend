package cdp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/net/websocket"
)

// Connect needs a browser that answers.
func TestConnect(t *testing.T) {
	t.Parallel()

	fake := newFake(t, nil)

	browser := connect(t, fake)
	if browser.currentTiming() != DefaultTiming || browser.Closed() {
		t.Errorf("a new connection: timing %+v, closed %v", browser.currentTiming(), browser.Closed())
	}

	fake.server.Close()

	if _, err := Connect(testContext(t), fake.address, &Tabs{}); err == nil {
		t.Error("connected to a closed server")
	}
}

// With BF_CDP_LOG set, the protocol is logged on stderr, each line cut to 300 bytes of valid UTF-8.
// serial: swaps os.Stderr.
func TestConnectLogs(t *testing.T) {
	t.Setenv("BF_CDP_LOG", "1")

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	stderr := os.Stderr

	os.Stderr = writer
	defer func() { os.Stderr = stderr }()

	fake := newFake(t, nil)

	browser, err := Connect(testContext(t), fake.address, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}

	long := strings.Repeat("é", 400) // two bytes each: a cut at 300 bytes would split one
	if err := browser.Call(testContext(t), "Test.logged", map[string]any{"text": long}, nil); err != nil {
		t.Fatal(err)
	}

	browser.Close()
	<-browser.closed

	os.Stderr = stderr

	writer.Close()

	raw, _ := io.ReadAll(reader)
	out := string(raw)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	found := false

	for _, line := range lines {
		if strings.Contains(line, "Test.logged") {
			found = true

			if len(line) > 320 || !strings.HasSuffix(line, "…") || !utf8.ValidString(line) {
				t.Errorf("logged line not cut to 300 bytes of valid text: %d bytes %q", len(line), line)
			}
		}
	}

	if !found {
		t.Errorf("the call was not logged: %q", out)
	}
}

func TestCallMatchesRepliesByID(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		switch message.Method {
		case "Test.slow":
			return reply{result: map[string]any{"n": 1}, delay: 80 * time.Millisecond}, true
		case "Test.fast":
			return reply{result: map[string]any{"n": 2}}, true
		}

		return reply{}, false
	})

	browser := connect(t, fake)

	var (
		slow struct {
			N int `json:"n"`
		}
		slowErr error
		group   sync.WaitGroup
	)
	group.Go(func() { slowErr = browser.Call(testContext(t), "Test.slow", map[string]any{"x": 1}, &slow) })
	fake.waitFor("Test.slow", 1)

	var fast struct {
		N int `json:"n"`
	}
	if err := browser.Call(testContext(t), "Test.fast", nil, &fast); err != nil || fast.N != 2 {
		t.Fatalf("fast: %v %+v", err, fast)
	}

	group.Wait()

	if slowErr != nil || slow.N != 1 {
		t.Fatalf("slow: %v %+v (answered out of order, must still match by id)", slowErr, slow)
	}

	slowCall, fastCall := fake.calls("Test.slow")[0], fake.calls("Test.fast")[0]
	if slowCall.ID == fastCall.ID || slowCall.Params["x"] != 1.0 || fastCall.Params != nil || slowCall.SessionID != "" {
		t.Errorf("messages %+v %+v", slowCall, fastCall)
	}

	// A nil result target ignores the result.
	if err := browser.Call(testContext(t), "Test.fast", nil, nil); err != nil {
		t.Error(err)
	}
}

func TestCallErrors(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		switch message.Method {
		case "Test.refused":
			return reply{err: "Not allowed"}, true
		case "Test.never":
			return reply{drop: true}, true
		case "Test.odd":
			return reply{result: []any{1}}, true // not the object asked for
		}

		return reply{}, false
	})

	browser := connect(t, fake)
	if err := browser.Call(testContext(t), "Test.refused", nil, nil); err == nil || err.Error() != "Test.refused: Not allowed (-32000)" {
		t.Errorf("protocol error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	if err := browser.Call(ctx, "Test.never", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("unanswered: %v", err)
	}

	browser.mutex.Lock()
	left := len(browser.pending)
	browser.mutex.Unlock()

	if left != 0 {
		t.Errorf("%d pending calls left after timeout", left)
	}

	if err := browser.Call(testContext(t), "Test.bad", map[string]any{"c": make(chan int)}, nil); err == nil {
		t.Error("unencodable params accepted")
	}

	var out struct{ N int }
	if err := browser.Call(testContext(t), "Test.odd", nil, &out); err == nil {
		t.Error("a result of the wrong shape decoded")
	}
}

func TestNonTextFramesAreSkipped(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	browser := connect(t, fake)
	fake.waitForConnection(t, browser)
	fake.mutex.Lock()
	connection := fake.connection
	fake.mutex.Unlock()
	fake.writeMu.Lock()
	websocket.Message.Send(connection, []byte{1, 2, 3}) // a binary frame
	fake.writeMu.Unlock()

	if err := browser.Call(testContext(t), "Test.ping", nil, nil); err != nil || browser.Closed() {
		t.Fatalf("connection must survive a binary frame: %v", err)
	}
}

// A message Chrome sends that does not parse (here a reply with a key twice) fails the call it answers,
// and an event like it is dropped: the connection goes on.
func TestUnreadableMessagesAreSkipped(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) { return reply{drop: true}, message.Method == "Test.twice" })
	browser := connect(t, fake)
	fake.waitForConnection(t, browser)

	callErr := make(chan error, 1)
	go func() { callErr <- browser.Call(testContext(t), "Test.twice", nil, nil) }()

	fake.waitFor("Test.twice", 1)
	fake.mutex.Lock()
	id := fake.messages[len(fake.messages)-1].ID
	connection := fake.connection
	fake.mutex.Unlock()
	fake.writeMu.Lock()
	websocket.Message.Send(connection, `{"method":"Test.event","params":{"a":1,"a":2}}`)
	websocket.Message.Send(connection, fmt.Sprintf(`{"id":%d,"result":{"v":1,"v":2}}`, id))
	fake.writeMu.Unlock()

	if err := <-callErr; err == nil || errors.Is(err, errClosed) {
		t.Errorf("the call with the unreadable reply: %v", err)
	}

	if err := browser.Call(testContext(t), "Test.ping", nil, nil); err != nil || browser.Closed() {
		t.Fatalf("connection must survive an unreadable message: %v", err)
	}
}

func TestConnectionClosed(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) { return reply{drop: true}, message.Method == "Test.hang" })
	browser := connect(t, fake)
	fake.waitForConnection(t, browser)

	if browser.Closed() {
		t.Fatal("closed too early")
	}

	callErr := make(chan error, 1)
	go func() { callErr <- browser.Call(context.Background(), "Test.hang", nil, nil) }()

	fake.waitFor("Test.hang", 1)
	fake.close()

	select {
	case err := <-callErr:
		if !errors.Is(err, errClosed) {
			t.Errorf("pending call: %v, want errClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending call not released when the connection closed")
	}

	<-browser.closed

	if !browser.Closed() {
		t.Error("Closed() false after close")
	}

	if err := browser.Call(testContext(t), "Test.after", nil, nil); !errors.Is(err, errClosed) {
		t.Errorf("call after close: %v", err)
	}
}

// Closing the connection stops routing events to its tabs; the tabs stay open.
func TestBrowserClose(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)

	browser, tab := newTab(t, fake)
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}

	browser.mutex.Lock()
	routed := len(browser.tabs)
	browser.mutex.Unlock()

	if routed != 0 {
		t.Errorf("%d tabs still routed", routed)
	}

	if _, ok := tab.events.pop(); ok {
		t.Error("the tab's events were not closed")
	}

	if len(fake.calls("Target.closeTarget")) != 0 {
		t.Error("closing the connection closed the tab")
	}
}

func TestQueue(t *testing.T) {
	t.Parallel()

	events := newQueue()
	events.push(event{Method: "a"})
	events.push(event{Method: "b"})

	got := make(chan string, 3)

	go func() {
		for {
			popped, ok := events.pop()
			if !ok {
				close(got)
				return
			}

			got <- popped.Method
		}
	}()

	if <-got != "a" || <-got != "b" {
		t.Fatal("order")
	}

	events.push(event{Method: "c"})

	if <-got != "c" {
		t.Fatal("pop must wake for a later push")
	}

	events.close()

	if _, ok := <-got; ok {
		t.Fatal("pop must end after close")
	}

	events.push(event{Method: "d"})

	if _, ok := events.pop(); ok {
		t.Error("push after close must be dropped")
	}
}
