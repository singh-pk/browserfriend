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
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/singh-pk/browserfriend/internal/proc"
)

// fakeBrowser answers /json/version like Chrome's debugging port, and speaks just enough DevTools
// protocol on its websocket for the package's own connections (closing the browser, asking its process
// id) and for CheckAt.
type fakeBrowser struct {
	srv     *httptest.Server
	port    int
	ws      string // webSocketDebuggerUrl it reports
	version string

	// mu guards what follows; tests change the answers with set while the fake serves.
	mu      sync.Mutex
	status  int                   // the status /json/version answers with
	created int                   // pages Target.createTarget made, named T1, T2, ...
	evals   func(expr string) any // Runtime.evaluate result value
	pages   map[string]string     // page tabs Target.getTargets lists (id -> URL)
	pid     int                   // the browser process SystemInfo.getProcessInfo reports (0: none)
	refuse  string                // a method answered with a protocol error
	hung    bool                  // Browser.close is acknowledged but the browser keeps running
	methods []string
	params  []map[string]any
	closed  atomic.Bool // Browser.close was called: the port stops answering
}

// unstartedFakeBrowser is a fake browser that answers nowhere yet (see serve).
func unstartedFakeBrowser(t *testing.T) *fakeBrowser {
	t.Helper()
	f := &fakeBrowser{version: "Chrome/142.0.0.0", status: 200}
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		if f.closed.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		f.mu.Lock()
		status, ws := f.status, f.ws
		f.mu.Unlock()
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"Browser": f.version, "webSocketDebuggerUrl": ws})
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

// serve makes the fake browser answer on ln.
func (f *fakeBrowser) serve(t *testing.T, ln net.Listener) {
	f.mu.Lock()
	f.port = ln.Addr().(*net.TCPAddr).Port
	f.ws = "ws://127.0.0.1:" + strconv.Itoa(f.port) + "/devtools/browser/0b6c1f2e-1234"
	f.mu.Unlock()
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
		answer := map[string]any{"id": m.ID, "sessionId": m.SessionID}
		if m.Method == f.refuse {
			answer["error"] = map[string]any{"code": -32000, "message": "refused"}
		} else {
			answer["result"] = f.result(m.Method, m.Params)
		}
		f.mu.Unlock()
		b, _ := json.Marshal(answer)
		websocket.Message.Send(ws, string(b))
	}
}

// result answers a command; f.mu is held.
func (f *fakeBrowser) result(method string, params map[string]any) map[string]any {
	res := map[string]any{}
	switch method {
	case "Target.createTarget": // a new page; closeTarget leaves it listed, as Chrome can for a moment
		f.created++
		id := "T" + strconv.Itoa(f.created)
		if f.pages == nil {
			f.pages = map[string]string{}
		}
		u, _ := params["url"].(string)
		f.pages[id] = u
		res["targetId"] = id
	case "Target.attachToTarget":
		id, _ := params["targetId"].(string)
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
		for id, u := range f.pages {
			infos = append(infos, map[string]any{"targetId": id, "type": "page", "url": u})
		}
		res["targetInfos"] = infos
	case "SystemInfo.getProcessInfo":
		res["processInfo"] = []any{map[string]any{"type": "renderer", "id": f.pid + 1}, map[string]any{"type": "browser", "id": f.pid}}
	case "Runtime.evaluate":
		expr, _ := params["expression"].(string)
		var v any
		if f.evals != nil {
			v = f.evals(expr)
		}
		res["result"] = map[string]any{"type": "string", "value": v}
	}
	return res
}

// set changes what the fake answers while it serves.
func (f *fakeBrowser) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// config is c pointed at the fake's port, with an installed browser that does not exist.
func (f *fakeBrowser) config(c Config) Config {
	c.Port = f.port
	c.Browser = "no-such-browser"
	return c
}

// called reports whether the browser was sent method.
func (f *fakeBrowser) called(method string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.methods, method)
}

// methodsCalled lists the protocol methods the browser was sent.
func (f *fakeBrowser) methodsCalled() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.methods)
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

// quietConfig is tempConfig on a port where nothing answers.
func quietConfig(t *testing.T) Config {
	t.Helper()
	c := tempConfig(t)
	c.Port = closedPort(t)
	return c
}

// freedPort is a local port that was free a moment ago, for something the test starts on it.
func freedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// silentListener is a port that accepts connections and says nothing, like a hung browser or another
// program, open until the test ends.
func silentListener(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// fakeExe writes a shell script standing in for Chrome.
func fakeExe(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the browser")
	}
	exe := filepath.Join(t.TempDir(), "chrome")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// launchingExe is a fake Chrome that brings f up on the port it is told (--remote-debugging-port) and
// prints its address, as Chrome does. The test's own process serves f: the script asks for it by
// writing the port to a file and waits until it answers. Each launch adds an x to the file "ran" next
// to it (see launches).
func launchingExe(t *testing.T, f *fakeBrowser) string {
	t.Helper()
	exe := fakeExe(t, `echo x >> "$(dirname "$0")/ran"
for a; do case "$a" in --remote-debugging-port=*) port="${a#*=}";; esac; done
d="$(dirname "$0")"
echo "$port" > "$d/want.tmp" && mv "$d/want.tmp" "$d/want"
for i in $(seq 100); do [ -f "$d/up" ] && break; sleep 0.05; done
echo "DevTools listening on ws://127.0.0.1:$port/devtools/browser/0b6c1f2e-1234" >&2`)
	dir := filepath.Dir(exe)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
			b, err := os.ReadFile(filepath.Join(dir, "want"))
			if err != nil {
				continue
			}
			ln, err := net.Listen("tcp", "127.0.0.1:"+strings.TrimSpace(string(b)))
			if err != nil {
				t.Error(err)
				return
			}
			f.serve(t, ln)
			os.WriteFile(filepath.Join(dir, "up"), nil, 0o600)
			return
		}
	}()
	return exe
}

// launches is how many times the fake Chrome exe was started.
func launches(exe string) int {
	ran, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "ran"))
	return strings.Count(string(ran), "x")
}

// fakeHolder starts a process of the test's own whose command line names the profile, and points the
// profile's SingletonLock at it, as a browser running on the profile would.
func fakeHolder(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := fakeProcess(t, dir, args...)
	lockTo(t, dir, cmd.Process.Pid)
	return cmd
}

// lockTo points the profile's SingletonLock at pid, under this computer's name.
func lockTo(t *testing.T, dir string, pid int) {
	t.Helper()
	host, _ := os.Hostname()
	lockLink(t, dir, host+"-"+strconv.Itoa(pid))
}

// lockLink makes the profile's SingletonLock a link to target.
func lockLink(t *testing.T, dir, target string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	lock := filepath.Join(dir, "SingletonLock")
	os.Remove(lock)
	if err := os.Symlink(target, lock); err != nil {
		t.Skip("no symlinks here:", err)
	}
}

// holdLockfile leaves a lockfile in the profile that cannot be removed, as Chrome's on Windows while
// it runs (here a folder that is not empty): the profile is held by something that cannot be checked.
func holdLockfile(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "lockfile", "held"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// fakeProcess starts a process that waits, with args naming the profile in dir; Cleanup ends it.
func fakeProcess(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	return waiting(t, ":", append([]string{"--user-data-dir=" + dir}, args...)...)
}

// waiting starts /bin/sh with args, running setup and then waiting on its stdin, held open until
// Cleanup. It returns once setup has run.
func waiting(t *testing.T, setup string, args ...string) *exec.Cmd {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell process stands in for the browser; Chrome's lock on Windows names no process")
	}
	cmd := exec.Command("/bin/sh", append([]string{"-c", setup + "; echo ready; read x", "sh"}, args...)...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("the fake process did not start: %q %v", line, err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	t.Cleanup(func() { cmd.Process.Kill(); stdin.Close(); <-done })
	return cmd
}

// alive reports whether pid runs (a zombie counts as gone).
func alive(t *testing.T, pid int) bool {
	t.Helper()
	_, a, err := proc.Args(pid)
	if err != nil {
		t.Skip("no process table:", err)
	}
	return a
}
