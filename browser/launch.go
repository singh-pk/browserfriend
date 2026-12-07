package browser

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// launch starts the browser detached, so it outlives the engine, without taking the person's focus, and
// returns its debugging websocket once Chrome prints it on stderr, instead of polling the port. On
// failure it returns the message for the person instead.
func launch(exe string, args []string, wait time.Duration) (ws, failure string) {
	if bundle := appBundle(runtime.GOOS, exe); bundle != "" {
		return launchInBackground(bundle, args, wait)
	}
	return launchDirect(exe, args, wait)
}

// appBundle is the macOS app bundle exe belongs to, or "" when it is started directly. macOS makes an
// app started directly the active one, over whatever the person is doing; an app bundle started by
// LaunchServices with open -g stays in the background. Elsewhere, and for a program outside a bundle,
// the browser starts directly; with --no-startup-window it opens no window of its own, and the engine
// opens its windows without focus.
func appBundle(goos, exe string) string {
	if goos != "darwin" {
		return ""
	}
	if i := strings.Index(exe, ".app/Contents/MacOS/"); i > 0 {
		return exe[:i+len(".app")]
	}
	return ""
}

// launchDirect starts exe as a child of the engine, in a session of its own.
func launchDirect(exe string, args []string, wait time.Duration) (ws, failure string) {
	cmd := exec.Command(exe, args...)
	detach(cmd)
	pr, pw, err := os.Pipe()
	if err != nil {
		return "", "Could not start the browser: " + err.Error()
	}
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return "", "Could not start the browser: " + err.Error()
	}
	pw.Close() // the child holds its own copy
	return awaitDevTools(ReadDevToolsURL(pr), func() <-chan error {
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		return exited
	}(), wait)
}

// argValue is the value of the first argument that starts with flag ("--name="), or "".
func argValue(args []string, flag string) string {
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, flag); ok {
			return v
		}
	}
	return ""
}

// stderrFile is the file in the profile folder where a browser started through LaunchServices (macOS)
// writes its stderr; it holds Chrome's own messages and is replaced at each launch.
const stderrFile = "browser-stderr.log"

// devToolsURLIn is the address in a whole "DevTools listening on ws://..." line of a browser's stderr,
// or "" while there is none yet.
func devToolsURLIn(b []byte) string {
	for line := range strings.Lines(string(b)) {
		if !strings.HasSuffix(line, "\n") {
			break // still being written
		}
		if _, ws, ok := strings.Cut(line, "DevTools listening on "); ok && strings.HasPrefix(strings.TrimSpace(ws), "ws://") {
			return strings.TrimSpace(ws)
		}
	}
	return ""
}

// awaitDevTools waits for the browser's debugging address on ready, or for exited to say the browser
// is gone, for at most wait.
func awaitDevTools(ready <-chan string, exited <-chan error, wait time.Duration) (ws, failure string) {
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	gone := func(err error) string {
		return fmt.Sprintf("The browser exited before its debugging port opened (%v).", err)
	}
	select {
	case ws, ok := <-ready:
		if ok {
			return ws, ""
		}
		select {
		case err := <-exited:
			return "", gone(err)
		case <-timeout.C:
		}
	case err := <-exited:
		// The line may still be in the pipe, read after the exit.
		select {
		case ws, ok := <-ready:
			if ok {
				return ws, ""
			}
			return "", gone(err)
		case <-timeout.C:
		}
	case <-timeout.C:
	}
	return "", fmt.Sprintf("Browser started but its debugging port did not answer within %d seconds.", int(wait/time.Second))
}
