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
	t          *testing.T
	server     *httptest.Server
	address    string // websocket URL to Connect to
	mutex      sync.Mutex
	writeMu    sync.Mutex
	connection *websocket.Conn
	messages   []fakeMessage
	// handle answers a command; ok false falls back to defaultReply. Change it with setHandle once the
	// fake serves.
	handle func(message fakeMessage) (response reply, ok bool)
}

type fakeMessage struct {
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

func newFake(t *testing.T, handle func(fakeMessage) (reply, bool)) *fakeChrome {
	t.Helper()
	fake := &fakeChrome{t: t, handle: handle}
	fake.server = httptest.NewServer(websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler:   fake.serve,
	})

	t.Cleanup(fake.server.Close)
	fake.address = "ws" + strings.TrimPrefix(fake.server.URL, "http") + "/devtools/browser/fake"

	return fake
}

// refuse answers method with a protocol error.
func refuse(method, errorMessage string) func(fakeMessage) (reply, bool) {
	return func(message fakeMessage) (reply, bool) { return reply{err: errorMessage}, message.Method == method }
}

// setHandle replaces the script while the connection is live.
func (f *fakeChrome) setHandle(handle func(fakeMessage) (reply, bool)) {
	f.mutex.Lock()
	f.handle = handle
	f.mutex.Unlock()
}

func (f *fakeChrome) serve(socket *websocket.Conn) {
	f.mutex.Lock()
	f.connection = socket
	f.mutex.Unlock()

	for {
		var data string
		if err := websocket.Message.Receive(socket, &data); err != nil {
			return
		}

		var message fakeMessage
		if err := json.Unmarshal([]byte(data), &message); err != nil {
			f.t.Errorf("fake chrome: bad message %q: %v", data, err)
			continue
		}

		f.mutex.Lock()
		f.messages = append(f.messages, message)
		handle := f.handle
		f.mutex.Unlock()

		response, ok := reply{}, false
		if handle != nil {
			response, ok = handle(message)
		}

		if !ok {
			response = defaultReply(message)
		}

		if response.drop {
			continue
		}

		if response.delay > 0 {
			go func() { time.Sleep(response.delay); f.answer(message, response) }()
		} else {
			f.answer(message, response)
		}
	}
}

func (f *fakeChrome) answer(message fakeMessage, response reply) {
	out := map[string]any{"id": message.ID}
	if message.SessionID != "" {
		out["sessionId"] = message.SessionID
	}

	switch {
	case response.err != "":
		out["error"] = map[string]any{"code": -32000, "message": response.err}
	case response.result != nil:
		out["result"] = response.result
	default:
		out["result"] = map[string]any{}
	}

	f.send(out)

	if response.after != nil {
		response.after()
	}
}

func defaultReply(message fakeMessage) reply {
	switch message.Method {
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

func (f *fakeChrome) send(value any) {
	encoded, _ := json.Marshal(value)

	f.mutex.Lock()
	connection := f.connection
	f.mutex.Unlock()
	f.writeMu.Lock()
	defer f.writeMu.Unlock()

	websocket.Message.Send(connection, string(encoded))
}

// event sends a protocol event on a tab's session.
func (f *fakeChrome) event(session, method string, params any) {
	f.send(map[string]any{"method": method, "sessionId": session, "params": params})
}

func (f *fakeChrome) close() {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.connection.Close()
}

// calls returns the commands received for method.
func (f *fakeChrome) calls(method string) []fakeMessage {
	return f.matching(func(name string) bool { return name == method })
}

// inputs returns the Input.* commands received.
func (f *fakeChrome) inputs() []fakeMessage {
	return f.matching(func(name string) bool { return strings.HasPrefix(name, "Input.") })
}

func (f *fakeChrome) matching(match func(method string) bool) []fakeMessage {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	var out []fakeMessage

	for _, message := range f.messages {
		if match(message.Method) {
			out = append(out, message)
		}
	}

	return out
}

func (f *fakeChrome) methods() []string {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	var out []string

	for _, message := range f.messages {
		out = append(out, message.Method)
	}

	return out
}

// waitFor waits until count commands for method have arrived.
func (f *fakeChrome) waitFor(method string, count int) []fakeMessage {
	f.t.Helper()

	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if calls := f.calls(method); len(calls) >= count {
			return calls
		}
	}

	f.t.Fatalf("waited for %d %s, got %v", count, method, f.methods())

	return nil
}

// waitForConnection makes sure the server side has the connection (Connect returns before serve runs).
func (f *fakeChrome) waitForConnection(t *testing.T, browser *Browser) {
	t.Helper()

	if err := browser.Call(testContext(t), "Test.hello", nil, nil); err != nil {
		t.Fatal(err)
	}
}

// pageWorld is a fake browser that creates numbered targets (T1, T2...) and lists the ones not closed,
// with the person's own tab USER. gone closes a tab as the person would, by hand.
func pageWorld(t *testing.T) (fake *fakeChrome, gone func(id string)) {
	t.Helper()

	var mutex sync.Mutex

	created, open := 0, map[string]bool{}
	fake = newFake(t, func(message fakeMessage) (reply, bool) {
		mutex.Lock()
		defer mutex.Unlock()

		switch message.Method {
		case "Target.createTarget":
			created++
			id := fmt.Sprintf("T%d", created)
			open[id] = true

			return reply{result: map[string]any{"targetId": id}}, true
		case "Target.attachToTarget":
			return reply{result: map[string]any{"sessionId": "S" + message.Params["targetId"].(string)}}, true
		case "Target.closeTarget":
			delete(open, message.Params["targetId"].(string))
			return reply{result: map[string]any{}}, true
		case "Target.getTargets":
			targetInfos := []any{map[string]any{"targetId": "USER", "type": "page"}} // the person's own tab
			for id := range open {
				targetInfos = append(targetInfos, map[string]any{"targetId": id, "type": "page"})
			}

			return reply{result: map[string]any{"targetInfos": targetInfos}}, true
		}

		return reply{}, false
	})

	gone = func(id string) {
		mutex.Lock()
		delete(open, id)
		mutex.Unlock()
	}

	return fake, gone
}

// connect connects to fake with a registry of its own; the connection closes when the test ends.
func connect(t *testing.T, fake *fakeChrome) *Browser {
	t.Helper()
	return connectWith(t, fake, &Tabs{})
}

func connectWith(t *testing.T, fake *fakeChrome, tabs *Tabs) *Browser {
	t.Helper()

	browser, err := Connect(context.Background(), fake.address, tabs)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { browser.Close() })

	return browser
}

// fast is a timing with no pauses, for tests that only look at what is sent.
var fast = Timing{Pace: 0, InputAckMs: 8000}

// newTab connects to fake and opens a background tab (T1 on session S1), with input at full speed.
func newTab(t *testing.T, fake *fakeChrome) (*Browser, *Tab) {
	t.Helper()
	browser := connect(t, fake)
	browser.SetTiming(fast)

	tab, err := browser.NewTab(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}

	return browser, tab
}

// testContext is a context that ends 5 s from now or with the test.
func testContext(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	return ctx
}

// findChrome finds a Chrome to test against: $BF_CHROME, else the usual install places.
func findChrome() string {
	if path := os.Getenv("BF_CHROME"); path != "" {
		return path
	}

	for _, path := range []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser"} {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}

	if path, err := exec.LookPath("chrome"); err == nil {
		return path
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

	executable := findChrome()
	if executable == "" {
		t.Skip("no Chrome found")
	}

	// Port 0: Chrome picks a free port and says which on stderr ("DevTools listening on ws://..."), so
	// nothing polls.
	profile := t.TempDir()
	command := exec.Command(executable, "--headless=new", "--remote-debugging-port=0", "--user-data-dir="+profile, "--no-first-run", "--no-default-browser-check", "about:blank")

	stderr, err := command.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := proctest.Start(t, command, profile); err != nil {
		t.Fatal(err)
	}

	ready := make(chan string, 1)

	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			if _, address, ok := strings.Cut(scanner.Text(), "DevTools listening on "); ok {
				ready <- strings.TrimSpace(address)
				break
			}
		}

		close(ready)
		io.Copy(io.Discard, stderr) // keep draining so Chrome never blocks on a full pipe
	}()

	address, ok := <-ready // Chrome either prints the line or exits, which closes the pipe
	if !ok {
		t.Fatal("headless Chrome exited before its debugging port opened")
	}

	browser, err := Connect(context.Background(), address, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { browser.Close() })

	return browser
}

// chromeTab opens a foreground tab in a real headless Chrome, closed when the test ends, and a context
// for the test's work in it.
func chromeTab(t *testing.T) (*Browser, *Tab, context.Context) {
	t.Helper()
	browser := headless(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	tab, err := browser.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { tab.Close(ctx) })

	return browser, tab, ctx
}
