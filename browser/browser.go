// Package browser runs a product's own browser window for one session: a dedicated, persistent profile
// with a local debugging port. No "Allow" prompt, no access to the person's everyday tabs. The person
// signs in to each site once. The engine drives it over the leak-free client in package cdp.
//
// Each session is described by a Config the product builds from its own settings on every call. Several
// sessions (each with its own port, profile folder and session file) run side by side in one process.
// The package keeps no state of its own but a lock per profile folder, so two calls on one session
// never launch or close its browser at once.
//
// Give each session its own *cdp.Tabs registry and pass it to every call for that session (Start,
// Finish, CheckBrowser, and the product's own connections). A registry shared by sessions does no harm
// (it keeps each tab with the browser it was opened in), but one per session is the rule.
package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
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
			"edge":     {`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`, `C:\Program Files\Microsoft\Edge\Application\msedge.exe`},
			"brave":    {`C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe`},
			"chromium": {},
		}
	}
	return map[string][]string{}
}

// Find returns the browser executable: c.Executable when it exists, else the first installed path for
// c.Browser, or "" when none is found.
func Find(c Config) string {
	if c.Executable != "" && exists(c.Executable) {
		return c.Executable
	}
	for _, path := range candidates()[c.browserKind()] {
		if exists(path) {
			return path
		}
	}
	return ""
}

// URL is the browser's local debugging address.
func URL(c Config) string {
	return fmt.Sprintf("http://127.0.0.1:%d", c.Port)
}

// Running is what the debugging port answered.
type Running struct {
	Running bool   `json:"running"`
	Version string `json:"version,omitempty"`
	ws      string
}

// IsRunning asks the session's debugging port for the browser's version, briefly.
func IsRunning(c Config) Running {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", URL(c)+"/json/version", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return Running{}
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return Running{}
	}
	var v struct {
		Browser string `json:"Browser"`
		WS      string `json:"webSocketDebuggerUrl"`
	}
	json.NewDecoder(res.Body).Decode(&v)
	return Running{Running: true, Version: v.Browser, ws: v.WS}
}

// WSURL is the debugging websocket of the browser on the session's port, or "" when none answers.
func WSURL(c Config) string { return IsRunning(c).ws }

// StartResult is what Start did.
type StartResult struct {
	OK             bool   `json:"ok"`
	AlreadyRunning bool   `json:"already_running,omitempty"`
	BrowserURL     string `json:"browser_url"`
	ProfileDir     string `json:"profile_dir"`
	Message        string `json:"message"`
	// Code says why it failed, as a short fixed code for usage stats: config, tabs, stale, no_answer,
	// port, unclean, not_found, profile, launch or session.
	Code string `json:"-"`
	ws   string
}

// newTabPage is what Start opens when it is given no pages, so the person sees the window.
const newTabPage = "chrome://newtab/"

// Start opens the session's browser for the person on urls (a new tab page when there are none), or
// opens them in it as tabs when it is already open. A browser the person asked for stays open when the
// engine's work ends (Finish). The pages open on a connection made with tabs, the session's own
// registry, so they load through its sandbox.
func Start(c Config, urls []string, tabs *cdp.Tabs) StartResult {
	if len(urls) == 0 {
		urls = []string{newTabPage}
	}
	return start(c, urls, tabs, false)
}

// start makes sure the session's browser runs on its port, deciding by what is on the port
// (DecidePort), and opens urls in it. auto marks a browser the engine starts only for its own work,
// which Finish closes again. One call at a time per profile in this process.
func start(c Config, urls []string, tabs *cdp.Tabs, auto bool) StartResult {
	res := StartResult{BrowserURL: URL(c), ProfileDir: c.ProfileDir}
	if err := c.Validate(); err != nil {
		res.Message, res.Code = err.Error(), "config"
		return res
	}
	l := c.lock()
	defer l.unlock()
	for range 3 { // closing a stale browser frees the port or the profile; then decide again
		st := probePort(c)
		switch DecidePort(st) {
		case Reuse:
			res.OK, res.AlreadyRunning, res.ws = true, true, st.ws
			res.Message = c.title() + " is already open."
			if !auto {
				keepForPerson(c, st.ws)
			}
			if len(urls) > 0 {
				if err := openTabs(st.ws, urls, tabs); err != nil {
					res.OK, res.Code = false, "tabs"
					res.Message += " Could not open the pages in it: " + err.Error()
				} else {
					res.Message += fmt.Sprintf(" Opened %d page(s) in it as new tabs.", len(urls))
				}
			}
			return res
		case CloseStale:
			if err := stopProcess(c, st.holderPID); err != nil {
				res.Message, res.Code = err.Error(), "stale"
				return res
			}
			continue
		case Refuse:
			res.Message, res.Code = c.title()+" is open but does not answer. Quit it and try again.", "no_answer"
			return res
		case MovePort:
			if Find(c) == "" {
				break // reported below, before anything is changed
			}
			if to, ok := l.movedOff(c.Port); ok {
				c.Port = to
				res.BrowserURL = URL(c)
				continue // decide again on the port the session moved to
			}
			old := c.Port
			if err := moveToFreePort(&c); err != nil {
				res.Message, res.Code = fmt.Sprintf("Port %d is taken by another program, and moving to another port failed: %v", old, err), "port"
				return res
			}
			l.from, l.to = old, c.Port
			res.Message = fmt.Sprintf("Port %d is taken by another program, so %s now uses port %d (saved in settings). ", old, c.name(), c.Port)
			res.BrowserURL = URL(c)
		}
		var again bool
		if res, again = launchFor(c, urls, tabs, auto, res); !again {
			return res
		}
	}
	res.OK, res.Message, res.Code = false, c.title()+" would not start cleanly. Quit it and try again.", "unclean"
	return res
}

// launchFor launches the browser on the session's port and opens urls in it. again reports a browser
// that came up somewhere other than 127.0.0.1 on the session's port (another browser took the port
// first, so Chrome listened elsewhere): it is closed, and the port is decided again.
func launchFor(c Config, urls []string, tabs *cdp.Tabs, auto bool, res StartResult) (_ StartResult, again bool) {
	exe := Find(c)
	if exe == "" {
		res.Message, res.Code = fmt.Sprintf("Could not find %s. Set the browser's executable in settings.", c.browserKind()), "not_found"
		return res, false
	}
	if err := c.ensureDir(c.ProfileDir); err != nil { // the product may refuse: Chrome would recreate deleted data
		res.Message, res.Code = res.Message+"Could not prepare the browser profile: "+err.Error(), "profile"
		return res, false
	}
	ws, failure := launch(exe, LaunchArgs(c), 10*time.Second)
	if failure != "" {
		res.Message, res.Code = res.Message+failure, "launch"
		return res, false
	}
	if !onPort(ws, c.Port) {
		closeBrowser(ws)
		return res, true
	}
	if err := recordSession(c, ws, auto); err != nil {
		closeBrowser(ws) // a browser the session cannot recognise would be closed as stale next time
		res.Message, res.Code = res.Message+"Could not record the browser session: "+err.Error(), "session"
		return res, false
	}
	res.OK, res.ws = true, ws
	res.Message += "Opened " + c.name() + "."
	if len(urls) > 0 {
		if err := openTabs(ws, urls, tabs); err != nil {
			res.Message += " Could not open the pages in it: " + err.Error()
		}
	}
	return res, false
}

// onPort reports whether the debugging websocket ws is on 127.0.0.1 at port.
func onPort(ws string, port int) bool {
	u, err := url.Parse(ws)
	return err == nil && u.Host == net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// openTabs opens urls as tabs in the browser at ws, the last one in front of its window, without
// raising the window or taking the person's focus.
func openTabs(ws string, urls []string, tabs *cdp.Tabs) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, ws, tabs)
	if err != nil {
		return err
	}
	defer b.Close()
	for _, u := range urls {
		if err := b.ShowPerson(ctx, u); err != nil {
			return err
		}
	}
	return nil
}

// control connects to the browser at ws only to control it (close it, ask its process id): it opens no
// pages, so it needs neither the process's tab registry nor its sandbox.
func control(ctx context.Context, ws string) (*cdp.Browser, error) {
	return cdp.Connect(ctx, ws, &cdp.Tabs{})
}

// ReadDevToolsURL reads a browser's stderr for "DevTools listening on ws://..." and sends that address
// once; the channel closes without one when the stream ends first. The rest of the stream is drained,
// so the browser never blocks on a full pipe.
func ReadDevToolsURL(r io.ReadCloser) <-chan string {
	ready := make(chan string, 1)
	go func() {
		defer r.Close()
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			if _, ws, ok := strings.Cut(sc.Text(), "DevTools listening on "); ok {
				ready <- strings.TrimSpace(ws)
				break
			}
		}
		close(ready)
		io.Copy(io.Discard, r)
	}()
	return ready
}

// LaunchArgs starts the person's own installed browser as a normal browser with the session's profile.
// It leaves out everything test tools add (--enable-automation, --headless, --disable-blink-features,
// --remote-allow-origins=*, a temporary profile), so pages see an ordinary browser: no "controlled by
// automated test software" bar and navigator.webdriver false. It hides nothing either: no fingerprint
// changes and no patched browser. browser_test.go keeps it that way. It opens no window of its own
// (--no-startup-window): the engine opens its tabs and windows without taking the person's focus.
func LaunchArgs(c Config) []string {
	return []string{
		fmt.Sprintf("--remote-debugging-port=%d", c.Port),
		"--remote-debugging-address=127.0.0.1",
		"--user-data-dir=" + c.ProfileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--no-startup-window",
		// Several sites are worked at once, each in its own window. Without these, Chrome stops rendering
		// covered windows and holds their input, so only the front window could make progress.
		"--disable-backgrounding-occluded-windows",
		"--disable-renderer-backgrounding",
		"--disable-background-timer-throttling",
	}
}

// CheckOwned makes sure the browser answering on the port is the session's own, not the person's
// everyday Chrome or another session's (see Owned). The error wraps ErrNotOpen or ErrNotOwned (or
// ErrBadConfig), so a product can add its own hint without matching text.
func CheckOwned(c Config) error {
	_, err := owned(c)
	return err
}

// Ensure makes sure the session's browser runs (starting it for the engine's own work when it does
// not, see start) and returns its debugging websocket.
func Ensure(c Config) (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	r := start(c, nil, nil, true) // no pages to open, so no connection for them
	if !r.OK {
		return "", errors.New(r.Message)
	}
	return r.ws, nil
}
