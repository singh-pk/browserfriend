package browser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// recordSession keeps the debugging address of a browser Ensure launched. The address ends in an id
// that is new every launch, so ownedWebSocket can tell the session's browser from any other Chrome on
// the port. (Chrome writes its own DevToolsActivePort file only when started with port 0, not with a
// fixed port.)
func recordSession(config Config, webSocket string) error {
	if webSocket == "" {
		return nil
	}

	return config.writeFile(config.SessionFile, []byte(webSocket+"\n"), 0o600)
}

// readSession returns the recorded debugging address (the first line: older records add a second).
func readSession(config Config) string {
	contents, _ := os.ReadFile(config.SessionFile)
	webSocket, _, _ := strings.Cut(strings.TrimSpace(string(contents)), "\n")

	return webSocket
}

// ownedWebSocket reports whether the browser at webSocket is the session's own, started with its
// profile: its debugging id matches the one recorded at launch or Chrome's DevToolsActivePort file in
// the profile, or its process is the one holding the profile.
func ownedWebSocket(config Config, webSocket string) bool {
	if readSession(config) == webSocket {
		return true
	}

	profile := config.ProfileDir
	if contents, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort")); err == nil {
		if lines := strings.Split(strings.TrimSpace(string(contents)), "\n"); len(lines) >= 2 && strings.HasSuffix(webSocket, strings.TrimSpace(lines[1])) {
			return true
		}
	}

	pid, held := holder(profile)

	return held == ourHolder && browserPID(webSocket) == pid
}

// browserPID asks the browser at webSocket for its own process id (0 when it cannot say). It is asked
// only when a browser started on the session's profile is running, to tell whether that is the one on
// the port.
func browserPID(webSocket string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	connection, err := control(ctx, webSocket)
	if err != nil {
		return 0
	}
	defer connection.Close()

	var info struct {
		ProcessInfo []struct {
			Type string `json:"type"`
			ID   int    `json:"id"`
		} `json:"processInfo"`
	}
	if connection.Call(ctx, "SystemInfo.getProcessInfo", nil, &info) != nil {
		return 0
	}

	for _, process := range info.ProcessInfo {
		if process.Type == "browser" {
			return process.ID
		}
	}

	return 0
}
