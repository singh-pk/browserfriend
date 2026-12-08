package browser

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"
)

// Headless starts a throwaway headless Chrome with a temporary profile, for work that needs no
// signed-in browser. It starts as LaunchArgs says (so background tabs are not throttled), on a port
// Chrome picks itself and names on stderr, so nothing is polled. It returns the debugging websocket and
// a stop function that closes the browser, waits for it and its helper processes to end, and removes
// the profile.
func Headless(executable string) (string, func(), error) {
	profile, err := os.MkdirTemp("", "browserfriend-headless-")
	if err != nil {
		return "", nil, err
	}

	args := append(LaunchArgs(Config{ProfileDir: profile}), "--headless=new", "--window-size=1200,800", "about:blank")

	command, exited, webSocket, failure := start(executable, args, 20*time.Second)
	if command == nil {
		os.RemoveAll(profile)
		return "", nil, errors.New(failure)
	}

	var once sync.Once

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

	if failure != "" {
		stop()
		return "", nil, errors.New(failure)
	}

	return webSocket, stop, nil
}

// closeBrowser asks the browser at webSocket to quit, waiting up to 5 s to reach it. It reports whether
// the browser was reached; it does not wait for it to exit.
func closeBrowser(webSocket string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	connection, err := control(ctx, webSocket)
	if err != nil {
		return false
	}

	connection.Call(ctx, "Browser.close", nil, nil) // it may drop the connection before it answers
	connection.Close()

	return true
}
