package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/internal/safefile"
)

// record is what the session file says of the browser Ensure launched. Its debugging address ends in an
// id that is new every launch, so ownedWebSocket can tell the session's browser from any other Chrome
// on the port. (Chrome writes its own DevToolsActivePort file only when started with port 0, not with a
// fixed port.)
type record struct {
	webSocket string
	person    bool // the person asked for it (Start): Finish leaves it open
	console   bool // started keeping a console log (Config.Console)
}

// recordSession keeps the record in a private folder: the address on the first line, then the marks.
func recordSession(config Config, session record) error {
	if err := safefile.MkdirAll(filepath.Dir(config.SessionFile), 0o700); err != nil {
		return err
	}

	marks := map[bool]string{true: " person"}[session.person] + map[bool]string{true: " console"}[session.console]

	return safefile.Write(config.SessionFile, []byte(session.webSocket+"\n"+strings.TrimSpace(marks)+"\n"), 0o600)
}

// readSession returns the record.
func readSession(config Config) record {
	contents, _ := os.ReadFile(config.SessionFile)
	webSocket, rest, _ := strings.Cut(strings.TrimSpace(string(contents)), "\n")
	marks := strings.Fields(rest)

	return record{strings.TrimSpace(webSocket), slices.Contains(marks, "person"), slices.Contains(marks, "console")}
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
	if readSession(config).webSocket == webSocket {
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
