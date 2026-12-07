package browser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// recordSession keeps the debugging address of a browser Ensure launched. The address ends in an id
// that is new every launch, so ownedWS can tell the session's browser from any other Chrome on the
// port. (Chrome writes its own DevToolsActivePort file only when started with port 0, not with a fixed
// port.)
func recordSession(c Config, ws string) error {
	if ws == "" {
		return nil
	}
	return c.writeFile(c.SessionFile, []byte(ws+"\n"), 0o600)
}

// readSession returns the recorded debugging address (the first line: older records add a second).
func readSession(c Config) string {
	b, _ := os.ReadFile(c.SessionFile)
	ws, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return ws
}

// ownedWS reports whether the browser at ws is the session's own, started with its profile: its
// debugging id matches the one recorded at launch or Chrome's DevToolsActivePort file in the profile,
// or its process is the one holding the profile.
func ownedWS(c Config, ws string) bool {
	if readSession(c) == ws {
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
