package browser

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// stderrFile is the file in the profile folder where a browser started through LaunchServices writes its
// stderr; it holds Chrome's own messages and is replaced at each launch.
const stderrFile = "browser-stderr.log"

// launch starts the browser without taking the person's focus, and returns its debugging websocket
// once Chrome prints it on stderr, or the message for the person on failure. macOS makes an app started
// directly the active one, over whatever the person is doing; an app bundle started by LaunchServices
// with open -g stays in the background. A program outside a bundle starts directly.
func launch(executable, profile string, args []string, wait time.Duration) (webSocket, failure string) {
	if bundle := appBundle(executable); bundle != "" {
		return launchInBackground(bundle, profile, args, wait)
	}

	return launchDirect(executable, args, wait)
}

// appBundle is the app bundle executable belongs to, or "" when it is outside one.
func appBundle(executable string) string {
	if index := strings.Index(executable, ".app/Contents/MacOS/"); index > 0 {
		return executable[:index+len(".app")]
	}

	return ""
}

// launchInBackground starts the app bundle through LaunchServices with open -g, so it does not become
// the active app, and a new instance (-n) even when the person's everyday copy of the browser is open.
// open can send the browser's stderr only to a path. It goes to a plain file in the profile, where
// Chrome prints its debugging address as it does to a child's: a pipe there would outlive this process's
// reading end, and writes into it would leave Chrome's crash reporter running for good after the
// browser quits. The file is started afresh each launch.
func launchInBackground(bundle, profile string, args []string, wait time.Duration) (webSocket, failure string) {
	return openInBackground(func(openArgs []string) ([]byte, error) {
		return exec.Command("/usr/bin/open", openArgs...).CombinedOutput()
	}, bundle, profile, args, wait)
}

// openInBackground is launchInBackground with open run by runOpen, given open's arguments.
func openInBackground(runOpen func(args []string) ([]byte, error), bundle, profile string, args []string, wait time.Duration) (webSocket, failure string) {
	file := filepath.Join(profile, stderrFile)
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "Could not start the browser: " + err.Error() // the last launch's address would be read
	}

	output, err := runOpen(openArgs(bundle, file, args))
	if err != nil {
		return "", "Could not start the browser: " + strings.TrimSpace(err.Error()+" "+string(output))
	}

	waitFor(wait, func() bool {
		stderr, _ := os.ReadFile(file)
		webSocket = devToolsURLIn(stderr)

		return webSocket != ""
	})

	if webSocket == "" {
		return "", fmt.Sprintf("Browser started but its debugging port did not answer within %d seconds (its messages are in %s).", int(wait/time.Second), file)
	}

	return webSocket, ""
}

// openArgs is the open command line for the bundle: in the background (-g), as a new instance (-n),
// its stderr to the file, and args passed to the browser.
func openArgs(bundle, stderr string, args []string) []string {
	return append([]string{"-g", "-n", "-a", bundle, "--stderr", stderr, "--args"}, args...)
}

// devToolsURLIn is the address in a whole "DevTools listening on ws://..." line of a browser's stderr,
// or "" while there is none yet.
func devToolsURLIn(stderr []byte) string {
	for line := range strings.Lines(string(stderr)) {
		if !strings.HasSuffix(line, "\n") {
			break // still being written
		}

		if webSocket := listening(line); webSocket != "" {
			return webSocket
		}
	}

	return ""
}
