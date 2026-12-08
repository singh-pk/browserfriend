package browser

import (
	"strings"
	"testing"
)

// An incomplete Config is refused before anything is probed, launched, closed or written: with no
// SavePort a move to a free port would be forgotten, and the next call would close the session's own
// browser as stale; with port 0 every call would. Close needs only the profile folder, the session
// file and the port.
func TestValidate(t *testing.T) {
	t.Parallel()

	good := temporaryConfig(t)
	if err := good.validate(true); err != nil {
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

		if err := config.validate(false); !incomplete(err) {
			t.Errorf("%s: %v", name, err)
		}

		if _, err := Ensure(config); !incomplete(err) {
			t.Errorf("%s: Ensure %v", name, err)
		}

		if err := Close(config); !incomplete(err) {
			t.Errorf("%s: Close %v", name, err)
		}
	}

	for _, port := range []int{1, 65535} {
		config := good

		config.Port = port
		if err := config.validate(true); err != nil {
			t.Errorf("port %d refused: %v", port, err)
		}
	}
}

// No SavePort: Ensure refuses (it may move the port); Close works.
func TestValidateWithoutSavePort(t *testing.T) {
	t.Parallel()

	config := quietConfig(t)

	config.SavePort = nil
	if _, err := Ensure(config); !incomplete(err) || !strings.Contains(err.Error(), "SavePort") {
		t.Errorf("Ensure without SavePort: %v", err)
	}

	if err := Close(config); err != nil {
		t.Errorf("Close without SavePort: %v", err)
	}
}

// incomplete reports whether err is about an incomplete Config.
func incomplete(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "browser: incomplete session config: ")
}

// Browser defaults to chrome.
func TestBrowserKind(t *testing.T) {
	t.Parallel()

	for kind, want := range map[string]string{"": "chrome", "edge": "edge"} {
		if got := (Config{Browser: kind}).browserKind(); got != want {
			t.Errorf("browser %q: %q, want %q", kind, got, want)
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
