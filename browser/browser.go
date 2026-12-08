// Package browser runs a session's own browser window: a dedicated, persistent profile with a local
// debugging port. No "Allow" prompt, no access to the person's everyday tabs. The person signs in to
// each site once. It is driven over the leak-free client in package cdp. Start opens it for the person,
// Finish ends a session's work in it, and Console reads what its pages printed.
//
// Each session is described by a Config built from settings on every call. Several sessions (each with
// its own port, profile folder and session file) can run side by side in one process. The package keeps
// no state of its own but a lock per profile folder, so two calls on one session never launch or close
// its browser at once.
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/internal/safefile"
)

func candidates() map[string][]string {
	home, _ := os.UserHomeDir()

	switch runtime.GOOS {
	case "darwin":
		return map[string][]string{
			"chrome":   {"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
			"edge":     {"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"},
			"brave":    {"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"},
			"chromium": {"/Applications/Chromium.app/Contents/MacOS/Chromium"},
		}
	case "linux":
		return map[string][]string{
			"chrome":   {"/usr/bin/google-chrome", "/usr/bin/google-chrome-stable"},
			"edge":     {"/usr/bin/microsoft-edge", "/usr/bin/microsoft-edge-stable"},
			"brave":    {"/usr/bin/brave-browser", "/usr/bin/brave"},
			"chromium": {"/usr/bin/chromium", "/usr/bin/chromium-browser", "/snap/bin/chromium"},
		}
	case "windows":
		return map[string][]string{
			"chrome": {
				`C:\Program Files\Google\Chrome\Application\chrome.exe`,
				`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
				filepath.Join(home, `AppData\Local\Google\Chrome\Application\chrome.exe`),
			},
			"edge":  {`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`, `C:\Program Files\Microsoft\Edge\Application\msedge.exe`},
			"brave": {`C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe`},
		}
	}

	return map[string][]string{}
}

// Kinds are the browsers browserfriend knows where to look for (Config.Browser). Windows has no
// standard place for chromium: it needs Config.Executable.
var Kinds = []string{"chrome", "edge", "brave", "chromium"}

// Find returns the browser executable: config.Executable when it exists, else the first installed path
// for config.Browser, or "" when none is found.
func Find(config Config) string {
	if config.Executable != "" && exists(config.Executable) {
		return config.Executable
	}

	for _, path := range candidates()[config.browserKind()] {
		if exists(path) {
			return path
		}
	}

	return ""
}

// WebSocketURL asks the session's debugging port for the browser's debugging websocket, briefly: "" when
// no browser answers.
func WebSocketURL(config Config) string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()

	request, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/json/version", config.Port), nil)

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return ""
	}

	var version struct {
		WebSocketURL string `json:"webSocketDebuggerUrl"`
	}
	json.NewDecoder(response.Body).Decode(&version)

	return version.WebSocketURL
}

// Ensure makes sure the session's browser runs on its port, deciding by what is on the port
// (decidePort), and returns its debugging websocket. One call at a time per profile in this process.
func Ensure(config Config) (string, error) {
	if err := config.validate(true); err != nil {
		return "", err
	}

	lock := config.lock()
	defer lock.unlock()

	note := "" // a port move, said before a later failure

	for range 3 { // closing a stale browser frees the port or the profile; then decide again
		state := probePort(config)

		switch decidePort(state) {
		case reuse:
			return state.webSocket, nil
		case closeStale:
			if err := stopProcess(config, state.holderPID); err != nil {
				return "", err
			}

			continue
		case refuse:
			return "", fmt.Errorf("%s is open but does not answer. Quit it and try again", browserTitle)
		case movePort:
			if Find(config) == "" {
				break // reported below, before anything is changed
			}

			if movedTo, ok := lock.movedOff(config.Port); ok {
				config.Port = movedTo
				continue // decide again on the port the session moved to
			}

			oldPort := config.Port
			if err := moveToFreePort(&config); err != nil {
				return "", fmt.Errorf("port %d is taken by another program, and moving to another port failed: %v", oldPort, err)
			}

			lock.from, lock.to = oldPort, config.Port
			note = fmt.Sprintf("Port %d is taken by another program, so %s now uses port %d (saved in settings). ", oldPort, browserName, config.Port)
		}

		webSocket, again, err := launchFor(config)
		if err != nil {
			return "", fmt.Errorf("%s%w", note, err)
		}

		if !again {
			return webSocket, nil
		}
	}

	return "", fmt.Errorf("%s would not start cleanly. Quit it and try again", browserTitle)
}

// ErrNotFound: Ensure (and Start) found no browser to launch: none installed where browserfriend looks
// for the kind, and no executable that exists is set.
var ErrNotFound = errors.New("could not find")

// launchFor launches the browser on the session's port. again reports a browser that came up somewhere
// other than 127.0.0.1 on the session's port (another browser took the port first, so Chrome listened
// elsewhere): it is closed, and the port is decided again.
func launchFor(config Config) (webSocket string, again bool, err error) {
	executable := Find(config)
	if executable == "" {
		return "", false, fmt.Errorf("%w %s: set the browser's executable in settings", ErrNotFound, config.browserKind())
	}

	if err := safefile.MkdirAll(config.ProfileDir, 0o700); err != nil {
		return "", false, errors.New("Could not prepare the browser profile: " + err.Error())
	}

	// A slow or busy computer can take well over 10 seconds to start Chrome; launch returns as soon as
	// the port answers, so the limit only bounds a launch that fails.
	webSocket, failure := launch(executable, config.ProfileDir, LaunchArgs(config), 30*time.Second)
	if failure != "" {
		return "", false, errors.New(failure)
	}

	if !onPort(webSocket, config.Port) {
		closeBrowser(webSocket)
		return "", true, nil
	}

	if err := recordSession(config, record{webSocket: webSocket, console: config.Console}); err != nil {
		closeBrowser(webSocket) // a browser the session cannot recognise would be closed as stale next time
		return "", false, errors.New("Could not record the browser session: " + err.Error())
	}

	return webSocket, false, nil
}

// onPort reports whether the debugging websocket webSocket is on 127.0.0.1 at port.
func onPort(webSocket string, port int) bool {
	parsed, err := url.Parse(webSocket)
	return err == nil && parsed.Host == net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// control connects to the browser at webSocket only to control it (close it, ask its process id): it
// opens no pages, so it needs no tab registry of the process's.
func control(ctx context.Context, webSocket string) (*cdp.Browser, error) {
	return cdp.Connect(ctx, webSocket, &cdp.Tabs{})
}

// LaunchArgs starts the person's own installed browser as a normal browser with the session's profile.
// It leaves out everything test tools add (--enable-automation, --headless, --disable-blink-features,
// --remote-allow-origins=*, a temporary profile), so pages see an ordinary browser: no "controlled by
// automated test software" bar and navigator.webdriver false. It hides nothing either: no fingerprint
// changes and no patched browser. browser_test.go keeps it that way. It opens no window of its own
// (--no-startup-window): tabs and windows are opened without taking the person's focus.
//
// With Config.Console it also keeps Chrome's own log in the profile (--enable-logging), where Chrome
// writes what pages print to their consoles and their uncaught errors. Pages can't see that log, unlike
// the DevTools Runtime domain that tools read the console with.
func LaunchArgs(config Config) []string {
	args := []string{
		fmt.Sprintf("--remote-debugging-port=%d", config.Port),
		"--remote-debugging-address=127.0.0.1",
		"--user-data-dir=" + config.ProfileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--no-startup-window",
		// Several sites are worked at once, each in its own window. Without these, Chrome stops rendering
		// covered windows and holds their input, so only the front window could make progress.
		"--disable-backgrounding-occluded-windows",
		"--disable-renderer-backgrounding",
		"--disable-background-timer-throttling",
	}

	if config.Console {
		args = append(args, "--enable-logging")
	}

	return args
}
