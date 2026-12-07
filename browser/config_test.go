package browser

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// An incomplete Config is refused before anything is probed, launched, closed or written: with no
// SavePort a move to a free port would be forgotten, and the next call would close the session's own
// browser as stale; with port 0 every call would. Close needs only the
// profile folder, the session file and the port; the Name is optional everywhere.
func TestValidate(t *testing.T) {
	t.Parallel()
	good := tempConfig(t)
	if err := good.Validate(); err != nil {
		t.Fatalf("complete config refused: %v", err)
	}
	for name, change := range map[string]func(*Config){
		"no profile":        func(c *Config) { c.ProfileDir = "" },
		"relative profile":  func(c *Config) { c.ProfileDir = "chrome-profile" },
		"trailing slash":    func(c *Config) { c.ProfileDir += "/" },
		"unclean profile":   func(c *Config) { c.ProfileDir += "/../x" },
		"root profile":      func(c *Config) { c.ProfileDir = "/" },
		"no session file":   func(c *Config) { c.SessionFile = "" },
		"relative session":  func(c *Config) { c.SessionFile = "browser-session" },
		"port 0":            func(c *Config) { c.Port = 0 },
		"negative port":     func(c *Config) { c.Port = -1 },
		"port over 65535":   func(c *Config) { c.Port = 65536 },
		"everything absent": func(c *Config) { *c = Config{} },
	} {
		c := good
		change(&c)
		if err := c.Validate(); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := Ensure(c); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: Ensure %v", name, err)
		}
		if err := Close(c); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: Close %v", name, err)
		}
	}
	// No SavePort: Ensure refuses (it may move the port); Close works.
	c := good
	c.SavePort = nil
	c.Port = closedPort(t)
	if _, err := Ensure(c); !errors.Is(err, ErrBadConfig) || !strings.Contains(err.Error(), "SavePort") {
		t.Errorf("Ensure without SavePort: %v", err)
	}
	if err := Close(c); err != nil {
		t.Errorf("Close without SavePort: %v", err)
	}
	// No Name: everything works, and messages say "the browser".
	c.Name, c.SavePort = "", good.SavePort
	if err := c.Validate(); err != nil {
		t.Errorf("no name refused: %v", err)
	}
	if c.title() != "The browser" {
		t.Errorf("no name: %q", c.title())
	}
	for _, p := range []int{1, 65535} {
		c := good
		c.Port = p
		if err := c.Validate(); err != nil {
			t.Errorf("port %d refused: %v", p, err)
		}
	}
}

// Close needs no SavePort: it closes the session's browser with the settings it has.
func TestCloseWithoutSavePort(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	recordSession(c, f.ws)
	c.SavePort = nil
	if err := Close(c); err != nil || !f.called("Browser.close") {
		t.Errorf("close: %v", err)
	}
}

// Close with an incomplete Config touches nothing, even a browser the session file names.
func TestCloseIncompleteConfig(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	recordSession(c, f.ws)
	c.SessionFile = "browser-session"
	if err := Close(c); !errors.Is(err, ErrBadConfig) || len(f.methodsCalled()) != 0 {
		t.Errorf("close: %v, calls %v", err, f.methodsCalled())
	}
}

// Two calls on one session at once in this process launch its browser once: the second waits for
// the first and finds the browser it opened.
func TestEnsureOneSessionConcurrently(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	c.Port = freedPort(t)
	c.Executable = launchingExe(t, f)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = Ensure(c) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Errorf("ensure: %v", err)
		}
	}
	ran, _ := os.ReadFile(filepath.Join(filepath.Dir(c.Executable), "ran"))
	if n := strings.Count(string(ran), "x"); n != 1 {
		t.Errorf("launched %d times", n)
	}
}

// Calls that wait while another moves the session off a port another program holds use the new port:
// one browser is launched, not one per call.
func TestEnsureOneSessionOnTakenPort(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c.Port = l.Addr().(*net.TCPAddr).Port
	c.Executable = launchingExe(t, f)
	var wg sync.WaitGroup
	ws := make([]string, 4)
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { ws[i], errs[i] = Ensure(c) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil || ws[i] != ws[0] {
			t.Errorf("ensure %d: %q, %v (first: %q)", i, ws[i], err, ws[0])
		}
	}
	ran, _ := os.ReadFile(filepath.Join(filepath.Dir(c.Executable), "ran"))
	if n := strings.Count(string(ran), "x"); n != 1 {
		t.Errorf("launched %d times", n)
	}
	// Once the other program lets go, a Config naming the old port (the person set it back) is used
	// as it is: the move is followed only while the old port is taken.
	l.Close()
	if back, err := Ensure(c); err != nil || back == ws[0] || !onPort(back, c.Port) {
		t.Errorf("back on the freed port: %q, %v", back, err)
	}
	ran, _ = os.ReadFile(filepath.Join(filepath.Dir(c.Executable), "ran"))
	if n := strings.Count(string(ran), "x"); n != 2 {
		t.Errorf("launched %d times in all, want a second launch on the freed port", n)
	}
}

// The session file is written through a temporary file of its own: a stale or foreign file at a fixed
// temporary name, or another writer, never breaks or mixes the record.
func TestWriteFileTemporaryName(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	if err := os.MkdirAll(c.SessionFile+".tmp", 0o700); err != nil { // squats the obvious name
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if err := c.writeFile(c.SessionFile, []byte(strings.Repeat(string(rune('a'+i)), 4096)), 0o600); err != nil {
				t.Errorf("write: %v", err)
			}
		})
	}
	wg.Wait()
	b, err := os.ReadFile(c.SessionFile)
	if err != nil || len(b) != 4096 || strings.Count(string(b), string(b[:1])) != 4096 {
		t.Errorf("mixed or missing record: %d bytes, %v", len(b), err)
	}
	if st, err := os.Stat(c.SessionFile); err == nil && runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("record mode %v", st.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(c.SessionFile))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") && e.Name() != filepath.Base(c.SessionFile)+".tmp" {
			t.Errorf("temporary file left: %s", e.Name())
		}
	}
}

// A hung browser's pid is signalled only when it is a real process other than this one: kill(0) and
// kill(-1) would reach this process's group or every process of the person's.
func TestStoppable(t *testing.T) {
	t.Parallel()
	for _, pid := range []int{0, -1, -42, os.Getpid()} {
		if stoppable(pid) {
			t.Errorf("pid %d stoppable", pid)
		}
	}
	if !stoppable(os.Getpid() + 1) {
		t.Error("another pid refused")
	}
	if runtime.GOOS != "windows" {
		if err := stopProcess(tempConfig(t), os.Getpid()); err == nil {
			t.Error("the process stopped itself")
		}
	}
}

// Close refuses a browser on the port that the session never recorded, with a message for the person.
func TestCloseRefusesAnother(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	if err := Close(c); err == nil || !strings.HasPrefix(err.Error(), "the browser on "+URL(c)+" is not the test browser") || f.closed.Load() {
		t.Errorf("close of another browser: %v", err)
	}
}

// The session file's first line is the address; older records add a second line, which is ignored.
func TestReadSession(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	ws := "ws://127.0.0.1:9333/devtools/browser/abc"
	for text, want := range map[string]string{ws + "\nauto\n": ws, ws + "\n": ws, ws: ws, "": ""} {
		os.WriteFile(c.SessionFile, []byte(text), 0o600)
		if got := readSession(c); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
