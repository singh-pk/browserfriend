package browser

import (
	"bufio"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/singh-pk/browserfriend/internal/proc"
)

// fakeBrowser answers /json/version like Chrome's debugging port, and speaks just enough DevTools
// protocol on its websocket for the package's own connections (closing the browser, asking its process
// id) and for CheckAt.
type fakeBrowser struct {
	server    *httptest.Server
	port      int
	webSocket string // webSocketDebuggerUrl it reports
	version   string

	// mutex guards what follows; tests change the answers with set while the fake serves.
	mutex    sync.Mutex
	status   int                         // the status /json/version answers with
	created  int                         // pages Target.createTarget made, named T1, T2, ...
	evaluate func(expression string) any // Runtime.evaluate result value
	pages    map[string]string           // page tabs Target.getTargets lists (id -> URL)
	pid      int                         // the browser process SystemInfo.getProcessInfo reports (0: none)
	refuse   string                      // a method answered with a protocol error
	hung     bool                        // Browser.close is acknowledged but the browser keeps running
	methods  []string
	params   []map[string]any
	closed   atomic.Bool // Browser.close was called: the port stops answering
}

// unstartedFakeBrowser is a fake browser that answers nowhere yet (see serve).
func unstartedFakeBrowser(t *testing.T) *fakeBrowser {
	t.Helper()

	fake := &fakeBrowser{version: "Chrome/142.0.0.0", status: 200}
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(writer http.ResponseWriter, request *http.Request) {
		if fake.closed.Load() {
			writer.WriteHeader(http.StatusServiceUnavailable)
			return
		}

		fake.mutex.Lock()
		status, webSocket := fake.status, fake.webSocket
		fake.mutex.Unlock()

		writer.WriteHeader(status)
		json.NewEncoder(writer).Encode(map[string]string{"Browser": fake.version, "webSocketDebuggerUrl": webSocket})
	})
	mux.Handle("/devtools/browser/", websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler:   fake.serveWebSocket,
	})

	fake.server = httptest.NewUnstartedServer(mux)
	fake.server.Listener.Close()

	return fake
}

// newFakeBrowser starts a fake browser on a port of its own.
func newFakeBrowser(t *testing.T) *fakeBrowser {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	fake := unstartedFakeBrowser(t)
	fake.serve(t, listener)

	return fake
}

// serve makes the fake browser answer on listener.
func (f *fakeBrowser) serve(t *testing.T, listener net.Listener) {
	f.mutex.Lock()
	f.port = listener.Addr().(*net.TCPAddr).Port
	f.webSocket = "ws://127.0.0.1:" + strconv.Itoa(f.port) + "/devtools/browser/0b6c1f2e-1234"
	f.mutex.Unlock()

	f.server.Listener = listener
	f.server.Start()
	t.Cleanup(f.server.Close)
}

func (f *fakeBrowser) serveWebSocket(connection *websocket.Conn) {
	for {
		var data string
		if websocket.Message.Receive(connection, &data) != nil {
			return
		}

		var message struct {
			ID        int64          `json:"id"`
			SessionID string         `json:"sessionId"`
			Method    string         `json:"method"`
			Params    map[string]any `json:"params"`
		}
		json.Unmarshal([]byte(data), &message)

		f.mutex.Lock()
		f.methods = append(f.methods, message.Method)
		f.params = append(f.params, message.Params)

		answer := map[string]any{"id": message.ID, "sessionId": message.SessionID}
		if message.Method == f.refuse {
			answer["error"] = map[string]any{"code": -32000, "message": "refused"}
		} else {
			answer["result"] = f.result(message.Method, message.Params)
		}
		f.mutex.Unlock()

		encoded, _ := json.Marshal(answer)
		websocket.Message.Send(connection, string(encoded))
	}
}

// result answers a command; f.mutex is held.
func (f *fakeBrowser) result(method string, params map[string]any) map[string]any {
	answer := map[string]any{}

	switch method {
	case "Target.createTarget": // a new page; closeTarget leaves it listed, as Chrome can for a moment
		f.created++

		id := "T" + strconv.Itoa(f.created)
		if f.pages == nil {
			f.pages = map[string]string{}
		}

		pageURL, _ := params["url"].(string)
		f.pages[id] = pageURL
		answer["targetId"] = id
	case "Target.attachToTarget":
		id, _ := params["targetId"].(string)
		answer["sessionId"] = "S-" + id
	case "Page.getFrameTree":
		answer["frameTree"] = map[string]any{"frame": map[string]any{"id": "F1"}}
	case "Page.createIsolatedWorld":
		answer["executionContextId"] = 3
	case "Browser.close":
		if !f.hung {
			f.closed.Store(true)
		}
	case "Target.getTargets":
		targetInfos := []any{}
		for id, pageURL := range f.pages {
			targetInfos = append(targetInfos, map[string]any{"targetId": id, "type": "page", "url": pageURL})
		}

		answer["targetInfos"] = targetInfos
	case "SystemInfo.getProcessInfo":
		answer["processInfo"] = []any{map[string]any{"type": "renderer", "id": f.pid + 1}, map[string]any{"type": "browser", "id": f.pid}}
	case "Runtime.evaluate":
		expression, _ := params["expression"].(string)

		var value any
		if f.evaluate != nil {
			value = f.evaluate(expression)
		}

		answer["result"] = map[string]any{"type": "string", "value": value}
	}

	return answer
}

// set changes what the fake answers while it serves.
func (f *fakeBrowser) set(change func()) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	change()
}

// config is the given Config pointed at the fake's port, with an installed browser that does not exist.
func (f *fakeBrowser) config(config Config) Config {
	config.Port = f.port
	config.Browser = "no-such-browser"

	return config
}

// called reports whether the browser was sent method.
func (f *fakeBrowser) called(method string) bool {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return slices.Contains(f.methods, method)
}

// methodsCalled lists the protocol methods the browser was sent.
func (f *fakeBrowser) methodsCalled() []string {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return slices.Clone(f.methods)
}

// paramsOf returns the parameters of each method call, in order.
func (f *fakeBrowser) paramsOf(method string) []map[string]any {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	var matching []map[string]any

	for i, called := range f.methods {
		if called == method {
			matching = append(matching, f.params[i])
		}
	}

	return matching
}

// temporaryConfig is a new session for this test: its profile and session file in a folder of its own.
func temporaryConfig(t *testing.T) Config {
	t.Helper()

	home := t.TempDir()

	return Config{
		ProfileDir:  filepath.Join(home, "chrome-profile"),
		SessionFile: filepath.Join(home, "browser-session"),
		Port:        9333,
		SavePort:    func(int) error { return nil },
	}
}

// quietConfig is temporaryConfig on a port where nothing answers.
func quietConfig(t *testing.T) Config {
	t.Helper()

	config := temporaryConfig(t)
	config.Port = closedPort(t)

	return config
}

// freedPort is a local port that was free a moment ago, for something the test starts on it.
func freedPort(t *testing.T) int {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	return listener.Addr().(*net.TCPAddr).Port
}

// silentListener is a port that accepts connections and says nothing, like a hung browser or another
// program, open until the test ends.
func silentListener(t *testing.T) int {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { listener.Close() })

	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			defer connection.Close()
		}
	}()

	return listener.Addr().(*net.TCPAddr).Port
}

// fakeExecutable writes a shell script standing in for Chrome.
func fakeExecutable(t *testing.T, script string) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the browser")
	}

	executable := filepath.Join(t.TempDir(), "chrome")

	// While the file is open for writing, a process another test forks in that moment holds it open too,
	// and running the file then fails with "text file busy" (golang.org/issue/22315). Forks wait for
	// ForkLock, so none happens while it is held.
	syscall.ForkLock.RLock()

	err := os.WriteFile(executable, []byte("#!/bin/sh\n"+script+"\n"), 0o755)

	syscall.ForkLock.RUnlock()

	if err != nil {
		t.Fatal(err)
	}

	return executable
}

// launchingExecutable is a fake Chrome that brings fake up on the port it is told
// (--remote-debugging-port) and prints its address, as Chrome does. The test's own process serves fake:
// the script asks for it by writing the port to a file and waits until it answers. Each launch adds an
// x to the file "ran" next to it (see launches).
func launchingExecutable(t *testing.T, fake *fakeBrowser) string {
	t.Helper()

	executable := fakeExecutable(t, `echo x >> "$(dirname "$0")/ran"
for a; do case "$a" in --remote-debugging-port=*) port="${a#*=}";; esac; done
d="$(dirname "$0")"
echo "$port" > "$d/want.tmp" && mv "$d/want.tmp" "$d/want"
for i in $(seq 100); do [ -f "$d/up" ] && break; sleep 0.05; done
echo "DevTools listening on ws://127.0.0.1:$port/devtools/browser/0b6c1f2e-1234" >&2`)
	folder := filepath.Dir(executable)

	done := make(chan struct{})

	t.Cleanup(func() { close(done) })

	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}

			wanted, err := os.ReadFile(filepath.Join(folder, "want"))
			if err != nil {
				continue
			}

			listener, err := net.Listen("tcp", "127.0.0.1:"+strings.TrimSpace(string(wanted)))
			if err != nil {
				t.Error(err)
				return
			}

			fake.serve(t, listener)
			os.WriteFile(filepath.Join(folder, "up"), nil, 0o600)

			return
		}
	}()

	return executable
}

// launches is how many times the fake Chrome executable was started.
func launches(executable string) int {
	ran, _ := os.ReadFile(filepath.Join(filepath.Dir(executable), "ran"))
	return strings.Count(string(ran), "x")
}

// fakeHolder starts a process of the test's own whose command line names the profile, and points the
// profile's SingletonLock at it, as a browser running on the profile would.
func fakeHolder(t *testing.T, profile string, args ...string) *exec.Cmd {
	t.Helper()

	command := fakeProcess(t, profile, args...)
	lockTo(t, profile, command.Process.Pid)

	return command
}

// lockTo points the profile's SingletonLock at pid, under this computer's name.
func lockTo(t *testing.T, profile string, pid int) {
	t.Helper()

	host, _ := os.Hostname()
	lockLink(t, profile, host+"-"+strconv.Itoa(pid))
}

// lockLink makes the profile's SingletonLock a link to target.
func lockLink(t *testing.T, profile, target string) {
	t.Helper()

	os.MkdirAll(profile, 0o755)
	lock := filepath.Join(profile, "SingletonLock")
	os.Remove(lock)

	if err := os.Symlink(target, lock); err != nil {
		t.Skip("no symlinks here:", err)
	}
}

// holdLockfile leaves a lockfile in the profile that cannot be removed, as Chrome's on Windows while
// it runs (here a folder that is not empty): the profile is held by something that cannot be checked.
func holdLockfile(t *testing.T, profile string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Join(profile, "lockfile", "held"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// fakeProcess starts a process that waits, with args naming the profile folder; Cleanup ends it.
func fakeProcess(t *testing.T, profile string, args ...string) *exec.Cmd {
	t.Helper()
	return waiting(t, ":", append([]string{"--user-data-dir=" + profile}, args...)...)
}

// waiting starts /bin/sh with args, running setup and then waiting on its stdin, held open until
// Cleanup. It returns once setup has run.
func waiting(t *testing.T, setup string, args ...string) *exec.Cmd {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("a shell process stands in for the browser; Chrome's lock on Windows names no process")
	}

	command := exec.Command("/bin/sh", append([]string{"-c", setup + "; echo ready; read x", "sh"}, args...)...)

	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("the fake process did not start: %q %v", line, err)
	}

	done := make(chan struct{})

	go func() { command.Wait(); close(done) }()

	t.Cleanup(func() { command.Process.Kill(); stdin.Close(); <-done })

	return command
}

// alive reports whether pid runs (a zombie counts as gone).
func alive(t *testing.T, pid int) bool {
	t.Helper()

	_, running, err := proc.Args(pid)
	if err != nil {
		t.Skip("no process table:", err)
	}

	return running
}
