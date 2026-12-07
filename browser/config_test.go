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

	"github.com/singh-pk/browserfriend/cdp"
)

// An incomplete Config is refused before anything is probed, launched, closed or written: with no
// SavePort a move to a free port would be forgotten, and the next call would close the session's own
// browser as stale; with port 0 every call would. Close, Finish, Owned and CheckOwned need only the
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
		if r := Start(c, nil, &cdp.Tabs{}); r.OK || r.Code != "config" {
			t.Errorf("%s: Start %+v", name, r)
		}
		if _, err := Ensure(c); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: Ensure %v", name, err)
		}
		if err := Close(c); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: Close %v", name, err)
		}
		if err := CheckOwned(c); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: CheckOwned %v", name, err)
		}
		if ok, why := Owned(c); ok || !strings.Contains(why, "incomplete session config") {
			t.Errorf("%s: Owned %v %q", name, ok, why)
		}
	}
	// No SavePort: Start and Ensure refuse (they may move the port); the rest work.
	c := good
	c.SavePort = nil
	c.Port = closedPort(t)
	if r := Start(c, nil, &cdp.Tabs{}); r.OK || r.Code != "config" || !strings.Contains(r.Message, "SavePort") {
		t.Errorf("Start without SavePort: %+v", r)
	}
	if _, err := Ensure(c); !errors.Is(err, ErrBadConfig) {
		t.Errorf("Ensure without SavePort: %v", err)
	}
	if err := Close(c); err != nil {
		t.Errorf("Close without SavePort: %v", err)
	}
	if err := CheckOwned(c); !errors.Is(err, ErrNotOpen) {
		t.Errorf("CheckOwned without SavePort: %v", err)
	}
	// No Name: everything works, and messages say "the browser".
	c.Name, c.SavePort = "", good.SavePort
	if err := c.Validate(); err != nil {
		t.Errorf("no name refused: %v", err)
	}
	if err := CheckOwned(c); err == nil || err.Error() != "the browser is not open" {
		t.Errorf("no name: %v", err)
	}
	for _, p := range []int{1, 65535} {
		c := good
		c.Port = p
		if err := c.Validate(); err != nil {
			t.Errorf("port %d refused: %v", p, err)
		}
	}
}

// Finish needs no SavePort: it closes the engine's browser with the settings it has.
func TestFinishWithoutSavePort(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	recordSession(c, f.ws, true)
	c.SavePort = nil
	if r := Finish(c, &cdp.Tabs{}, nil, true); !r.BrowserClosed {
		t.Errorf("finish: %+v", r)
	}
}

// Finish with an incomplete Config touches nothing, even a browser the session file names.
func TestFinishIncompleteConfig(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	recordSession(c, f.ws, true)
	c.SessionFile = "browser-session"
	if r := Finish(c, &cdp.Tabs{}, nil, true); r != (FinishResult{}) || len(f.methodsCalled()) != 0 {
		t.Errorf("finish: %+v, calls %v", r, f.methodsCalled())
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
	if r := Start(c, nil, &cdp.Tabs{}); r.AlreadyRunning || r.BrowserURL != URL(c) {
		t.Errorf("back on the freed port: %+v", r)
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

// A hung browser's pid is signalled only when it is a real process other than the engine: kill(0) and
// kill(-1) would reach the engine's group or every process of the person's.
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
			t.Error("the engine stopped itself")
		}
	}
}

// CheckOwned's errors are sentinels too, so a product adds its own hint (how to start the browser)
// without matching the message, which stays the one for the person.
func TestOwnedSentinels(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	c.Port = closedPort(t)
	err := CheckOwned(c)
	if !errors.Is(err, ErrNotOpen) || errors.Is(err, ErrNotOwned) || err.Error() != "the test browser is not open" {
		t.Errorf("not open: %v", err)
	}
	f := newFakeBrowser(t)
	c = f.config(tempConfig(t)) // a browser on the port that the session never recorded
	err = CheckOwned(c)
	if !errors.Is(err, ErrNotOwned) || errors.Is(err, ErrNotOpen) || !strings.HasPrefix(err.Error(), "the browser on "+URL(c)+" is not the test browser") {
		t.Errorf("not owned: %v", err)
	}
	if err := Close(c); !errors.Is(err, ErrNotOwned) || f.closed.Load() {
		t.Errorf("close of another browser: %v", err)
	}
}

// Only the exact "auto" marker says the engine started the browser for its own work: anything else
// written there (by hand, or by a newer or older product) leaves the browser the person's.
func TestReadSessionAutoMarker(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	ws := "ws://127.0.0.1:9333/devtools/browser/abc"
	for text, want := range map[string]bool{
		ws + "\nauto\n":      true,
		ws + "\nauto":        true,
		ws + "\n":            false,
		ws + "\nAuto\n":      false,
		ws + "\nautomatic\n": false,
		ws + "\nnot-auto\n":  false,
		ws + "\nperson\n":    false,
		"auto\n":             false,
	} {
		os.WriteFile(c.SessionFile, []byte(text), 0o600)
		if _, auto := readSession(c); auto != want {
			t.Errorf("%q: auto %v, want %v", text, auto, want)
		}
	}
}
