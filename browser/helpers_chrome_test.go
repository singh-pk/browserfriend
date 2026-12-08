//go:build !windows

package browser_test

// The *_chrome_test.go files drive real headless Chrome through the package's exported API, and run
// only with BF_CDP_TEST=1 (browsertest.Require). They are an external test package because browsertest
// imports browser.

import (
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/internal/proc/proctest"
)

// session is the settings of one test browser session: the port it keeps (SavePort writes
// it), read into a Config on every call.
type session struct {
	mutex sync.Mutex
	base  browser.Config
	port  int
}

// config is the session's Config as built now.
func (s *session) config() browser.Config {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	config := s.base
	config.Port = s.port

	return config
}

func (s *session) setPort(port int) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.port = port
}

// testSession is a temporary session, and its profile directory, whose browser is headless Chrome
// launched by Ensure on port, and closed when the test ends.
func testSession(t *testing.T, port int) (*session, string) {
	t.Helper()

	home := t.TempDir()
	settings := &session{port: port}
	settings.base = browser.Config{
		Name:        "the test browser",
		ProfileDir:  filepath.Join(home, "chrome-profile"),
		SessionFile: filepath.Join(home, "browser-session"),
		Executable:  browsertest.FakeBrowser(t),
		SavePort:    func(port int) error { settings.setPort(port); return nil },
	}

	profile := settings.base.ProfileDir

	t.Cleanup(func() {
		browser.Close(settings.config())

		if pid := lockPID(profile); pid > 0 && strings.Contains(commandLine(pid), profile) { // still there: the test's own browser
			syscall.Kill(pid, syscall.SIGKILL)
		}

		proctest.Gone(t, profile) // after a kill, the helpers end a moment later
	})

	return settings, profile
}

// lockPID is the process in the profile's SingletonLock, or 0.
func lockPID(profile string) int {
	target, err := os.Readlink(filepath.Join(profile, "SingletonLock"))
	if err != nil {
		return 0
	}

	pid, _ := strconv.Atoi(target[strings.LastIndex(target, "-")+1:])

	return pid
}

// commandLine is the command line of pid, "" when it has gone.
func commandLine(pid int) string {
	procCommandLine, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if len(procCommandLine) > 0 {
		return string(procCommandLine)
	}

	output, _ := exec.Command("/bin/ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output()

	return string(output)
}

// freePort is a local port free now, for a browser the test starts on it. It comes from 20000-29999,
// below the range the system hands out for port 0 (49152 up on macOS, 32768 up on Linux), so no other
// test's listener or Chrome on port 0 can take it in between; only another freePort could, one in ten
// thousand.
func freePort(t *testing.T) int {
	t.Helper()

	for range 100 {
		port := 20000 + rand.IntN(10000)
		if listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			listener.Close()
			return port
		}
	}

	t.Fatal("no free port in 20000-29999")

	return 0
}

// answers reports whether a browser's debugging endpoint answers on port.
func answers(port int) bool {
	client := http.Client{Timeout: 2 * time.Second}

	response, err := client.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/json/version")
	if err != nil {
		return false
	}

	response.Body.Close()

	return response.StatusCode == 200
}

// alive reports whether pid runs.
func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// inUse reports whether a live process holds the profile's SingletonLock.
func inUse(profile string) bool {
	pid := lockPID(profile)
	return pid > 0 && alive(pid)
}

// webSocketPort is the port of a debugging websocket address.
func webSocketPort(webSocket string) int {
	parsed, _ := url.Parse(webSocket)
	port, _ := strconv.Atoi(parsed.Port())

	return port
}
