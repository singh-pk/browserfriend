package browser

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// launchDirect starts executable as a child of this process, in a session of its own.
func launchDirect(executable string, args []string, wait time.Duration) (webSocket, failure string) {
	_, _, webSocket, failure = start(executable, args, wait)
	return webSocket, failure
}

// start starts executable detached, so it outlives this process, and returns its debugging websocket
// once Chrome prints it on stderr, instead of polling the port; on failure it returns the message for
// the person instead. exited delivers how the process ended, and is closed after that.
func start(executable string, args []string, wait time.Duration) (command *exec.Cmd, exited <-chan error, webSocket, failure string) {
	command = exec.Command(executable, args...)
	detach(command)

	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		return nil, nil, "", "Could not start the browser: " + err.Error()
	}

	command.Stderr = stderrWriter

	if err := command.Start(); err != nil {
		stderrReader.Close()
		stderrWriter.Close()

		return nil, nil, "", "Could not start the browser: " + err.Error()
	}

	stderrWriter.Close() // the child holds its own copy

	ended := make(chan error, 1)

	go func() { ended <- command.Wait(); close(ended) }()

	webSocket, failure = awaitDevTools(readDevToolsURL(stderrReader), ended, wait)

	return command, ended, webSocket, failure
}

// readDevToolsURL reads a browser's stderr for "DevTools listening on ws://..." and sends that address
// once; the channel closes without one when the stream ends first. The rest of the stream is drained,
// so the browser never blocks on a full pipe.
func readDevToolsURL(stderr io.ReadCloser) <-chan string {
	ready := make(chan string, 1)

	go func() {
		defer stderr.Close()

		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			if webSocket := listening(scanner.Text()); webSocket != "" {
				ready <- webSocket
				break
			}
		}

		close(ready)
		io.Copy(io.Discard, stderr)
	}()

	return ready
}

// listening is the address in a "DevTools listening on ws://..." line of a browser's stderr, or "".
func listening(line string) string {
	_, webSocket, _ := strings.Cut(line, "DevTools listening on ")
	if webSocket = strings.TrimSpace(webSocket); strings.HasPrefix(webSocket, "ws://") {
		return webSocket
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
