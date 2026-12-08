package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Headless starts a throwaway headless Chrome with a temporary profile, for work that needs no
// signed-in browser (printing a PDF, drawing an image). It returns the debugging websocket and a stop
// function that closes the browser, waits for it and all its helper processes to end, and removes the
// profile. The profile is a folder in temporaryFolder whose name starts with prefix (both required): a
// prefix of the caller's own, so its cleanup of left-over folders (after a crash) finds them.
// Chrome picks a free port itself and names its websocket on stderr, so nothing is polled.
func Headless(ctx context.Context, executable, temporaryFolder, prefix string) (string, func(), error) {
	if temporaryFolder == "" {
		return "", nil, errors.New("browser.Headless needs a temporary folder")
	}

	if prefix == "" || strings.ContainsAny(prefix, `/\`) {
		return "", nil, fmt.Errorf("browser.Headless needs a folder name prefix, not %q", prefix)
	}

	profile, err := os.MkdirTemp(temporaryFolder, prefix)
	if err != nil {
		return "", nil, err
	}

	command := exec.Command(executable, "--headless=new", "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1",
		"--user-data-dir="+profile, "--no-first-run", "--no-default-browser-check", "about:blank")
	detach(command) // a process group of its own, so stop can end the helpers with it

	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		os.RemoveAll(profile)
		return "", nil, err
	}

	command.Stderr = stderrWriter

	if err := command.Start(); err != nil {
		stderrReader.Close()
		stderrWriter.Close()
		os.RemoveAll(profile)

		return "", nil, err
	}

	stderrWriter.Close()

	exited := make(chan struct{})

	go func() { command.Wait(); close(exited) }()

	var (
		webSocket string
		once      sync.Once
	)

	stop := func() {
		once.Do(func() { // safe to call twice: a second kill could reach a reused process group
			if webSocket != "" {
				closeBrowser(webSocket) // lets Chrome shut down and stop writing to its profile
			}

			select {
			case <-exited:
			case <-time.After(5 * time.Second):
			}

			killGroup(command) // anything left of it, helpers included
			<-exited
			os.RemoveAll(profile)
		})
	}

	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	select {
	case got, ok := <-ReadDevToolsURL(stderrReader):
		if ok {
			webSocket = got
			return webSocket, stop, nil
		}

		stop()

		return "", nil, errors.New("headless Chrome exited before its debugging port opened")
	case <-waitCtx.Done():
		stop()
		return "", nil, errors.New("headless Chrome did not open its debugging port within 20 seconds")
	}
}

// closeBrowser asks the browser at webSocket to quit, waiting up to 5 s to reach it.
func closeBrowser(webSocket string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	askToClose(ctx, webSocket)
}

// askToClose asks the browser at webSocket to quit. It reports whether the browser was reached; it does
// not wait for it to exit.
func askToClose(ctx context.Context, webSocket string) bool {
	connection, err := control(ctx, webSocket)
	if err != nil {
		return false
	}

	connection.Call(ctx, "Browser.close", nil, nil) // it may drop the connection before it answers
	connection.Close()

	return true
}
