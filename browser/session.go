package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/internal/safefile"
)

// recordSession keeps the debugging address of a browser Ensure launched, in a private folder, and
// whether the person asked for it (Start): then Finish leaves it open. The address ends in an id that
// is new every launch, so ownedWebSocket can tell the session's browser from any other Chrome on the
// port. (Chrome writes its own DevToolsActivePort file only when started with port 0, not with a fixed
// port.)
func recordSession(config Config, webSocket string, person bool) error {
	if err := safefile.MkdirAll(filepath.Dir(config.SessionFile), 0o700); err != nil {
		return err
	}

	record := webSocket + "\n"
	if person {
		record += "person\n"
	}

	return safefile.Write(config.SessionFile, []byte(record), 0o600)
}

// readSession returns the recorded debugging address, and whether the person asked for the browser.
func readSession(config Config) (webSocket string, person bool) {
	contents, _ := os.ReadFile(config.SessionFile)
	webSocket, rest, _ := strings.Cut(strings.TrimSpace(string(contents)), "\n")

	return strings.TrimSpace(webSocket), strings.TrimSpace(rest) == "person"
}

// Owned's errors: no browser answers on the session's port, or the one that answers is not the
// session's own.
var (
	ErrNotOpen  = errors.New(browserName + " is not open")
	ErrNotOwned = errors.New("the browser on the port is not " + browserName)
)

// Owned returns the debugging websocket of the browser on config's port when it is the session's own
// (see ownedWebSocket). It returns ErrNotOpen when no browser answers, and ErrNotOwned when the one that
// answers is another: the person's own Chrome, or another session's browser.
func Owned(config Config) (string, error) {
	webSocket := WebSocketURL(config)
	if webSocket == "" {
		return "", ErrNotOpen
	}

	if !ownedWebSocket(config, webSocket) {
		return "", fmt.Errorf("%w (http://127.0.0.1:%d: another Chrome, or this one started by hand). Close it and start %s again", ErrNotOwned, config.Port, browserName)
	}

	return webSocket, nil
}

// ownedWebSocket reports whether the browser at webSocket is the session's own, started with its
// profile: its debugging id matches the one recorded at launch, or its process is the one holding the
// profile.
func ownedWebSocket(config Config, webSocket string) bool {
	if recorded, _ := readSession(config); recorded == webSocket {
		return true
	}

	pid, held := holder(config.ProfileDir)

	return held == ourHolder && browserPID(webSocket) == pid
}

// browserPID asks the browser at webSocket for its own process id (0 when it cannot say).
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
