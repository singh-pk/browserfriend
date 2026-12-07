package browser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// An incomplete Config is refused before anything is probed, launched, closed or written: with no
// SavePort a move to a free port would be forgotten, and the next call would close the session's own
// browser as stale; with port 0 every call would. Close needs only the profile folder, the session
// file and the port; the Name is optional everywhere.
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
	for _, p := range []int{1, 65535} {
		c := good
		c.Port = p
		if err := c.Validate(); err != nil {
			t.Errorf("port %d refused: %v", p, err)
		}
	}
}

// No SavePort: Ensure refuses (it may move the port); Close works.
func TestValidateWithoutSavePort(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	c.SavePort = nil
	if _, err := Ensure(c); !errors.Is(err, ErrBadConfig) || !strings.Contains(err.Error(), "SavePort") {
		t.Errorf("Ensure without SavePort: %v", err)
	}
	if err := Close(c); err != nil {
		t.Errorf("Close without SavePort: %v", err)
	}
}

// Messages name the browser by Config.Name, "the browser" when it has none, which is no reason to
// refuse a Config; Browser defaults to chrome.
func TestConfigNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, title string }{
		{"", "The browser"},
		{"the browser for account a", "The browser for account a"},
		{"évite's browser", "Évite's browser"},
	} {
		if got := (Config{Name: c.name}).title(); got != c.title {
			t.Errorf("title of %q: %q, want %q", c.name, got, c.title)
		}
	}
	c := tempConfig(t)
	c.Name = ""
	if err := c.Validate(); err != nil {
		t.Errorf("no name refused: %v", err)
	}
	if c.name() != "the browser" {
		t.Errorf("no name: %q", c.name())
	}
	for kind, want := range map[string]string{"": "chrome", "edge": "edge"} {
		if got := (Config{Browser: kind}).browserKind(); got != want {
			t.Errorf("browser %q: %q, want %q", kind, got, want)
		}
	}
}

// Without EnsureDir, a folder is made private; a relative one is refused rather than made under the
// working directory. With it, EnsureDir decides, asked for a private folder.
func TestEnsureDir(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a", "b")
	if err := (Config{}).ensureDir(dir); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(dir); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Errorf("folder not made private: %v", err)
	}
	if err := (Config{}).ensureDir("relative/dir"); err == nil {
		t.Error("a relative folder was made")
	}
	var asked os.FileMode
	refused := errors.New("the data was deleted")
	c := Config{EnsureDir: func(_ string, perm os.FileMode) error { asked = perm; return refused }}
	if err := c.ensureDir(dir); err != refused || asked != 0o700 {
		t.Errorf("EnsureDir: %v, asked for %v", err, asked)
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

// A move made under a session's lock is followed only by calls that still name the port moved from.
func TestMovedOff(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	l := c.lock()
	defer l.unlock()
	if _, ok := l.movedOff(c.Port); ok {
		t.Error("followed a move before any")
	}
	l.from, l.to = 9333, 20001
	if to, ok := l.movedOff(9333); !ok || to != 20001 {
		t.Errorf("from the old port: %d %v", to, ok)
	}
	if _, ok := l.movedOff(20001); ok {
		t.Error("followed a move from the new port")
	}
	other := tempConfig(t) // another profile: a lock of its own
	ol := other.lock()
	defer ol.unlock()
	if ol == l {
		t.Error("two profiles share a lock")
	}
}
