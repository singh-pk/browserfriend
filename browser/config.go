package browser

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Config is one session's browser: where its profile and launch record live, its port, which browser
// to run, and how settings take a change. It is built from settings on every call, so a port moved by
// SavePort is in the next Config. Each session has its own Config, profile folder, session file and
// port.
type Config struct {
	// ProfileDir is the browser's own profile (Chrome's user data folder). Absolute; required.
	ProfileDir string
	// SessionFile is where the debugging address of each launch is recorded, so the browser on the port
	// can be told from any other Chrome. Absolute; required; one per session.
	SessionFile string
	// Port is the local debugging port, 1 to 65535.
	Port int
	// Browser is which installed browser to run when Executable is not set: chrome, edge, brave or
	// chromium. Empty: chrome.
	Browser string
	// Executable is the browser program to run instead of an installed one, when it exists.
	Executable string
	// SavePort keeps a new port in the settings when another program holds Port and the browser moves
	// to a free one. Required by Ensure: a move that is not kept would make the
	// next call find the session's own browser on a port its settings do not name, and close it as
	// stale. It runs with the session's lock held (see below).
	SavePort func(port int) error
	// Console launches the browser keeping a log of what pages print to their consoles (see Console).
	Console bool
}

// Ensure and Close of one session hold a lock on its profile folder in this process while they run, and
// call SavePort with it held: it must not call Ensure or Close for the same session (it would wait for
// itself forever).

// Messages name the browser with these.
const (
	browserName  = "the browserfriend browser"
	browserTitle = "The browserfriend browser"
)

// validate reports what the Config lacks: an absolute profile folder and session file, a port from 1
// to 65535, and SavePort when needSavePort (Ensure may launch the browser and move its port; Close
// needs only the folder, the file and the port).
func (c Config) validate(needSavePort bool) error {
	var why string

	switch {
	case c.ProfileDir == "" || !filepath.IsAbs(c.ProfileDir):
		why = fmt.Sprintf("ProfileDir %q is not an absolute path", c.ProfileDir)
	case c.ProfileDir != filepath.Clean(c.ProfileDir) || filepath.Dir(c.ProfileDir) == c.ProfileDir:
		// Chrome's processes carry the folder exactly as given, and they are found by that spelling.
		why = fmt.Sprintf("ProfileDir %q is not a clean folder path below the root", c.ProfileDir)
	case c.SessionFile == "" || !filepath.IsAbs(c.SessionFile):
		why = fmt.Sprintf("SessionFile %q is not an absolute path", c.SessionFile)
	case c.Port < 1 || c.Port > 65535:
		why = fmt.Sprintf("Port %d is not 1 to 65535", c.Port)
	case needSavePort && c.SavePort == nil:
		why = "no SavePort"
	default:
		return nil
	}

	return fmt.Errorf("browser: incomplete session config: %s", why)
}

// browserKind is Config.Browser, or chrome.
func (c Config) browserKind() string {
	if c.Browser == "" {
		return "chrome"
	}

	return c.Browser
}

// exists reports whether path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// profileLocks holds one lock per profile folder: starting and closing a session's browser take it, so two calls on one session in this process never launch or close it at once.
var profileLocks sync.Map // cleaned ProfileDir -> *profileLock

// profileLock is a profile's lock and the last port move made under it in this process.
type profileLock struct {
	mutex    sync.Mutex
	from, to int // the session moved from port from to port to (both 0 before any move)
}

// lock takes the session's profile lock and returns it held.
func (c Config) lock() *profileLock {
	stored, _ := profileLocks.LoadOrStore(filepath.Clean(c.ProfileDir), &profileLock{})
	lock := stored.(*profileLock)
	lock.mutex.Lock()

	return lock
}

// unlock releases the lock.
func (l *profileLock) unlock() { l.mutex.Unlock() }

// movedOff is the port the session moved to from port, when it did so in this process; with the lock
// held. A call whose Config was read before that move was saved still names the old port: while
// another program holds it, the call follows the move instead of moving (and launching) again.
func (l *profileLock) movedOff(port int) (int, bool) {
	return l.to, l.from != 0 && l.from == port
}
