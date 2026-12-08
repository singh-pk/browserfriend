package browser

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// launch starts the browser detached, so it outlives this process, without taking the person's focus, and
// returns its debugging websocket once Chrome prints it on stderr, instead of polling the port. On
// failure it returns the message for the person instead.
func launch(executable string, args []string, wait time.Duration) (webSocket, failure string) {
	if bundle := appBundle(runtime.GOOS, executable); bundle != "" {
		return launchInBackground(bundle, args, wait)
	}

	return launchDirect(executable, args, wait)
}

// appBundle is the macOS app bundle executable belongs to, or "" when it is started directly. macOS
// makes an app started directly the active one, over whatever the person is doing; an app bundle
// started by LaunchServices with open -g stays in the background. Elsewhere, and for a program outside
// a bundle, the browser starts directly; with --no-startup-window it opens no window of its own, and
// its windows are opened without focus.
func appBundle(goos, executable string) string {
	if goos != "darwin" {
		return ""
	}

	if index := strings.Index(executable, ".app/Contents/MacOS/"); index > 0 {
		return executable[:index+len(".app")]
	}

	return ""
}

// launchDirect starts executable as a child of this process, in a session of its own.
func launchDirect(executable string, args []string, wait time.Duration) (webSocket, failure string) {
	command := exec.Command(executable, args...)
	detach(command)

	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		return "", "Could not start the browser: " + err.Error()
	}

	command.Stderr = stderrWriter

	if err := command.Start(); err != nil {
		stderrReader.Close()
		stderrWriter.Close()

		return "", "Could not start the browser: " + err.Error()
	}

	stderrWriter.Close() // the child holds its own copy

	return awaitDevTools(ReadDevToolsURL(stderrReader), func() <-chan error {
		exited := make(chan error, 1)
		go func() { exited <- command.Wait() }()

		return exited
	}(), wait)
}

// argValue is the value of the first argument that starts with flag ("--name="), or "".
func argValue(args []string, flag string) string {
	for _, arg := range args {
		if value, ok := strings.CutPrefix(arg, flag); ok {
			return value
		}
	}

	return ""
}

// devToolsURLIn is the address in a whole "DevTools listening on ws://..." line of a browser's stderr,
// or "" while there is none yet.
func devToolsURLIn(stderr []byte) string {
	for line := range strings.Lines(string(stderr)) {
		if !strings.HasSuffix(line, "\n") {
			break // still being written
		}

		if _, webSocket, ok := strings.Cut(line, "DevTools listening on "); ok && strings.HasPrefix(strings.TrimSpace(webSocket), "ws://") {
			return strings.TrimSpace(webSocket)
		}
	}

	return ""
}

// awaitDevTools waits for the browser's debugging address on ready, or for exited to say the browser
// is gone, for at most wait.
func awaitDevTools(ready <-chan string, exited <-chan error, wait time.Duration) (webSocket, failure string) {
	timeout := time.NewTimer(wait)
	defer timeout.Stop()

	gone := func(err error) string {
		return fmt.Sprintf("The browser exited before its debugging port opened (%v).", err)
	}

	select {
	case webSocket, ok := <-ready:
		if ok {
			return webSocket, ""
		}

		select {
		case err := <-exited:
			return "", gone(err)
		case <-timeout.C:
		}
	case err := <-exited:
		// The line may still be in the pipe, read after the exit.
		select {
		case webSocket, ok := <-ready:
			if ok {
				return webSocket, ""
			}

			return "", gone(err)
		case <-timeout.C:
		}
	case <-timeout.C:
	}

	return "", fmt.Sprintf("Browser started but its debugging port did not answer within %d seconds.", int(wait/time.Second))
}
