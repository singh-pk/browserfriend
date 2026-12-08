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

	good := temporaryConfig(t)
	if err := good.Validate(); err != nil {
		t.Fatalf("complete config refused: %v", err)
	}

	for name, change := range map[string]func(*Config){
		"no profile":        func(config *Config) { config.ProfileDir = "" },
		"relative profile":  func(config *Config) { config.ProfileDir = "chrome-profile" },
		"trailing slash":    func(config *Config) { config.ProfileDir += "/" },
		"unclean profile":   func(config *Config) { config.ProfileDir += "/../x" },
		"root profile":      func(config *Config) { config.ProfileDir = "/" },
		"no session file":   func(config *Config) { config.SessionFile = "" },
		"relative session":  func(config *Config) { config.SessionFile = "browser-session" },
		"port 0":            func(config *Config) { config.Port = 0 },
		"negative port":     func(config *Config) { config.Port = -1 },
		"port over 65535":   func(config *Config) { config.Port = 65536 },
		"everything absent": func(config *Config) { *config = Config{} },
	} {
		config := good
		change(&config)

		if err := config.Validate(); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: %v", name, err)
		}

		if _, err := Ensure(config); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: Ensure %v", name, err)
		}

		if err := Close(config); !errors.Is(err, ErrBadConfig) {
			t.Errorf("%s: Close %v", name, err)
		}
	}

	for _, port := range []int{1, 65535} {
		config := good

		config.Port = port
		if err := config.Validate(); err != nil {
			t.Errorf("port %d refused: %v", port, err)
		}
	}
}

// No SavePort: Ensure refuses (it may move the port); Close works.
func TestValidateWithoutSavePort(t *testing.T) {
	t.Parallel()

	config := quietConfig(t)

	config.SavePort = nil
	if _, err := Ensure(config); !errors.Is(err, ErrBadConfig) || !strings.Contains(err.Error(), "SavePort") {
		t.Errorf("Ensure without SavePort: %v", err)
	}

	if err := Close(config); err != nil {
		t.Errorf("Close without SavePort: %v", err)
	}
}

// Messages name the browser by Config.Name, "the browser" when it has none, which is no reason to
// refuse a Config; Browser defaults to chrome.
func TestConfigNames(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, title string }{
		{"", "The browser"},
		{"the browser for account a", "The browser for account a"},
		{"évite's browser", "Évite's browser"},
	} {
		if got := (Config{Name: test.name}).title(); got != test.title {
			t.Errorf("title of %q: %q, want %q", test.name, got, test.title)
		}
	}

	config := temporaryConfig(t)

	config.Name = ""
	if err := config.Validate(); err != nil {
		t.Errorf("no name refused: %v", err)
	}

	if config.name() != "the browser" {
		t.Errorf("no name: %q", config.name())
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

	folder := filepath.Join(t.TempDir(), "a", "b")
	if err := (Config{}).ensureDir(folder); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Stat(folder); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf("folder not made private: %v", err)
	}

	if err := (Config{}).ensureDir("relative/dir"); err == nil {
		t.Error("a relative folder was made")
	}

	var asked os.FileMode

	refused := errors.New("the data was deleted")

	config := Config{EnsureDir: func(_ string, permissions os.FileMode) error { asked = permissions; return refused }}
	if err := config.ensureDir(folder); err != refused || asked != 0o700 {
		t.Errorf("EnsureDir: %v, asked for %v", err, asked)
	}
}

// The session file is written through a temporary file of its own: a stale or foreign file at a fixed
// temporary name, or another writer, never breaks or mixes the record.
func TestWriteFileTemporaryName(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)
	if err := os.MkdirAll(config.SessionFile+".tmp", 0o700); err != nil { // squats the obvious name
		t.Fatal(err)
	}

	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			if err := config.writeFile(config.SessionFile, []byte(strings.Repeat(string(rune('a'+i)), 4096)), 0o600); err != nil {
				t.Errorf("write: %v", err)
			}
		})
	}

	group.Wait()

	record, err := os.ReadFile(config.SessionFile)
	if err != nil || len(record) != 4096 || strings.Count(string(record), string(record[:1])) != 4096 {
		t.Errorf("mixed or missing record: %d bytes, %v", len(record), err)
	}

	if info, err := os.Stat(config.SessionFile); err == nil && runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("record mode %v", info.Mode().Perm())
	}

	entries, _ := os.ReadDir(filepath.Dir(config.SessionFile))
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") && entry.Name() != filepath.Base(config.SessionFile)+".tmp" {
			t.Errorf("temporary file left: %s", entry.Name())
		}
	}
}

// A move made under a session's lock is followed only by calls that still name the port moved from.
func TestMovedOff(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)

	lock := config.lock()
	defer lock.unlock()

	if _, ok := lock.movedOff(config.Port); ok {
		t.Error("followed a move before any")
	}

	lock.from, lock.to = 9333, 20001
	if movedTo, ok := lock.movedOff(9333); !ok || movedTo != 20001 {
		t.Errorf("from the old port: %d %v", movedTo, ok)
	}

	if _, ok := lock.movedOff(20001); ok {
		t.Error("followed a move from the new port")
	}

	other := temporaryConfig(t) // another profile: a lock of its own

	otherLock := other.lock()
	defer otherLock.unlock()

	if otherLock == lock {
		t.Error("two profiles share a lock")
	}
}
