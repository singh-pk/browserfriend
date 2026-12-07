package browser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/singh-pk/browserfriend/fileutil"
)

// Config is one session's browser: where its profile and launch record live, its port, which browser
// to run, and how the product's settings take a change. The product builds it from its own settings on
// every call, so a port moved by SavePort is in the next Config. Each session has its own Config,
// profile folder, session file and port, and its own *cdp.Tabs registry.
type Config struct {
	// Name is how messages name this browser, starting lower case: "the browser for account a".
	// Empty: "the browser".
	Name string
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
	// SavePort keeps a new port in the product's settings when another program holds Port and the
	// browser moves to a free one. Required by Start and Ensure: a move that is not kept would make the
	// next call find the session's own browser on a port its settings do not name, and close it as
	// stale. It runs with the session's lock held (see below).
	SavePort func(port int) error
	// EnsureDir makes a folder the browser writes to (the profile, the session file's folder) with the
	// permissions given (always private to the person, 0700) when it is missing. The product may
	// refuse, e.g. once the person deleted its data: Chrome would recreate it. Nil: the folder is made
	// with os.MkdirAll; a relative path is refused.
	EnsureDir func(dir string, perm os.FileMode) error
}

// Start, Ensure, Close and Finish of one session hold a lock on its profile folder in this process
// while they run, and call SavePort and EnsureDir with it held: those must not call Start, Ensure,
// Close or Finish for the same session (it would wait for itself forever).

// ErrBadConfig is wrapped by every error about an incomplete Config.
var ErrBadConfig = errors.New("browser: incomplete session config")

// Validate reports what Start and Ensure need and the Config lacks: an absolute profile folder and
// session file, a port from 1 to 65535, and SavePort (they may launch the browser and move its port).
// Close, Finish, Owned and CheckOwned need only the folder, the file and the port.
func (c Config) Validate() error {
	if err := c.validateUse(); err != nil {
		return err
	}
	if c.SavePort == nil {
		return fmt.Errorf("%w: no SavePort", ErrBadConfig)
	}
	return nil
}

// validateUse reports what every session operation needs: the profile folder, the session file and
// the port.
func (c Config) validateUse() error {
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
	default:
		return nil
	}
	return fmt.Errorf("%w: %s", ErrBadConfig, why)
}

// name is Config.Name, or "the browser".
func (c Config) name() string {
	if c.Name == "" {
		return "the browser"
	}
	return c.Name
}

// title is the name starting with a capital, to begin a sentence.
func (c Config) title() string {
	n := c.name()
	r, size := utf8.DecodeRuneInString(n)
	return string(unicode.ToUpper(r)) + n[size:]
}

// browserKind is Config.Browser, or chrome.
func (c Config) browserKind() string {
	if c.Browser == "" {
		return "chrome"
	}
	return c.Browser
}

// ensureDir makes dir private to the person (0700) when missing, with the product's EnsureDir when it
// has one.
func (c Config) ensureDir(dir string) error {
	if c.EnsureDir != nil {
		return c.EnsureDir(dir, 0o700)
	}
	return fileutil.MkdirAll(dir, 0o700)
}

// writeFile writes data to file atomically (a crash mid-write never leaves half a file), through a
// temporary file of its own, making its folder first (private, with the Config's EnsureDir).
func (c Config) writeFile(file string, data []byte, perm os.FileMode) error {
	if err := c.ensureDir(filepath.Dir(file)); err != nil {
		return err
	}
	return fileutil.WriteAtomic(file, data, perm)
}

// exists reports whether path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// profileLocks holds one lock per profile folder: starting, closing and finishing a session's browser
// take it, so two calls on one session in this process never launch or close it at once.
var profileLocks sync.Map // cleaned ProfileDir -> *profileLock

// profileLock is a profile's lock and the last port move made under it in this process.
type profileLock struct {
	mu       sync.Mutex
	from, to int // the session moved from port from to port to (both 0 before any move)
}

// lock takes the session's profile lock and returns it held.
func (c Config) lock() *profileLock {
	m, _ := profileLocks.LoadOrStore(filepath.Clean(c.ProfileDir), &profileLock{})
	l := m.(*profileLock)
	l.mu.Lock()
	return l
}

// unlock releases the lock.
func (l *profileLock) unlock() { l.mu.Unlock() }

// movedOff is the port the session moved to from port, when it did so in this process; with the lock
// held. A call whose Config was read before that move was saved still names the old port: while
// another program holds it, the call follows the move instead of moving (and launching) again.
func (l *profileLock) movedOff(port int) (int, bool) {
	return l.to, l.from != 0 && l.from == port
}
