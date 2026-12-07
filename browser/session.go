package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// recordSession keeps the debugging address of a browser the engine launched, and auto when it was
// started only for the engine's own work. The address ends in an id that is new every launch, so Owned
// can tell the session's browser from any other Chrome on the port. (Chrome writes its own
// DevToolsActivePort file only when started with port 0, not with a fixed port.)
func recordSession(c Config, ws string, auto bool) error {
	if ws == "" {
		return nil
	}
	text := ws + "\n"
	if auto {
		text += "auto\n"
	}
	return c.writeFile(c.SessionFile, []byte(text), 0o600)
}

// readSession returns the recorded debugging address and whether the engine started that browser only
// for its own work.
func readSession(c Config) (ws string, auto bool) {
	b, err := os.ReadFile(c.SessionFile)
	if err != nil {
		return "", false
	}
	lines := strings.Fields(string(b))
	if len(lines) == 0 {
		return "", false
	}
	return lines[0], len(lines) > 1 && lines[1] == "auto"
}

// keepForPerson marks the recorded browser at ws as the person's: they asked for it, so the engine's
// work ending does not close it.
func keepForPerson(c Config, ws string) {
	if rec, auto := readSession(c); auto && rec == ws {
		recordSession(c, ws, false) // at worst Finish still takes it for the engine's
	}
}

// ErrNotOpen: no browser answers on the session's port.
var ErrNotOpen = errors.New("browser: not open")

// ErrNotOwned: the browser on the session's port is not the session's own (another Chrome, another
// session's browser, or one started by hand).
var ErrNotOwned = errors.New("browser: not the session's browser")

// reason is an error with the message for the person that is also one of the sentinels.
type reason struct {
	msg  string
	kind error
}

func (r reason) Error() string        { return r.msg }
func (r reason) Is(target error) bool { return target == r.kind }

// Owned reports whether the browser answering on the port is the session's own, started with its
// profile: its debugging id matches the one recorded at launch or Chrome's DevToolsActivePort file in
// the profile, or its process is the one holding the profile. When it is not, it says why.
func Owned(c Config) (bool, string) {
	ok, err := owned(c)
	if err != nil {
		return false, err.Error()
	}
	return ok, ""
}

func owned(c Config) (bool, error) {
	if err := c.validateUse(); err != nil {
		return false, err
	}
	r := IsRunning(c)
	if !r.Running || r.ws == "" {
		return false, reason{c.name() + " is not open", ErrNotOpen}
	}
	if ownedWS(c, r.ws) {
		return true, nil
	}
	return false, reason{fmt.Sprintf("the browser on %s is not %s (another Chrome, or this one started by hand). Close it and start %s again", URL(c), c.name(), c.name()), ErrNotOwned}
}

func ownedWS(c Config, ws string) bool {
	if rec, _ := readSession(c); rec == ws {
		return true
	}
	dir := c.ProfileDir
	if b, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort")); err == nil {
		if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) >= 2 && strings.HasSuffix(ws, strings.TrimSpace(lines[1])) {
			return true
		}
	}
	pid, st := holder(dir)
	return st == ourHolder && browserPID(ws) == pid
}

// browserPID asks the browser at ws for its own process id (0 when it cannot say). It is asked only when
// a browser started on the session's profile is running, to tell whether that is the one on the port.
func browserPID(ws string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b, err := control(ctx, ws)
	if err != nil {
		return 0
	}
	defer b.Close()
	var info struct {
		ProcessInfo []struct {
			Type string `json:"type"`
			ID   int    `json:"id"`
		} `json:"processInfo"`
	}
	if b.Call(ctx, "SystemInfo.getProcessInfo", nil, &info) != nil {
		return 0
	}
	for _, p := range info.ProcessInfo {
		if p.Type == "browser" {
			return p.ID
		}
	}
	return 0
}
