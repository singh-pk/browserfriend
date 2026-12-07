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

// launchInBackground starts the app bundle through LaunchServices with open -g, so it does not become
// the active app, and a new instance (-n) even when the person's everyday copy of the browser is open.
// open can send the browser's stderr only to a path. It goes to a plain file in the profile, where
// Chrome prints its debugging address as it does to a child's: a pipe there would outlive this process's
// reading end, and writes into it would leave Chrome's crash reporter running for good after the
// browser quits. The file is started afresh each launch.
func launchInBackground(bundle string, args []string, wait time.Duration) (ws, failure string) {
	return openInBackground(func(openArgs []string) ([]byte, error) {
		return exec.Command("/usr/bin/open", openArgs...).CombinedOutput()
	}, bundle, args, wait)
}

// openInBackground is launchInBackground with open run by runOpen, given open's arguments.
func openInBackground(runOpen func(args []string) ([]byte, error), bundle string, args []string, wait time.Duration) (ws, failure string) {
	dir := argValue(args, "--user-data-dir=")
	if dir == "" {
		return "", "Could not start the browser: no profile folder"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "Could not start the browser: " + err.Error()
	}
	file := filepath.Join(dir, stderrFile)
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "Could not start the browser: " + err.Error() // the last launch's address would be read
	}
	out, err := runOpen(openArgs(bundle, file, args))
	if err != nil {
		return "", "Could not start the browser: " + strings.TrimSpace(err.Error()+" "+string(out))
	}
	waitFor(wait, func() bool {
		b, _ := os.ReadFile(file)
		ws = devToolsURLIn(b)
		return ws != ""
	})
	if ws == "" {
		return "", fmt.Sprintf("Browser started but its debugging port did not answer within %d seconds (its messages are in %s).", int(wait/time.Second), file)
	}
	return ws, ""
}

// openArgs is the open command line for the bundle: in the background (-g), as a new instance (-n),
// its stderr to the file, and args passed to the browser.
func openArgs(bundle, stderr string, args []string) []string {
	return append([]string{"-g", "-n", "-a", bundle, "--stderr", stderr, "--args"}, args...)
}
