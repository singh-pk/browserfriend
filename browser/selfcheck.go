package browser

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// BrowserCheck is what a page can see about a session's browser: the signs anti-bot scripts read
// first. It only reports; nothing is changed or hidden.
type BrowserCheck struct {
	OK        bool     `json:"ok"`
	UserAgent string   `json:"user_agent"`
	Webdriver bool     `json:"webdriver"`
	Headless  bool     `json:"headless"`
	Plugins   int      `json:"plugins"`
	Languages []string `json:"languages"`
	HasChrome bool     `json:"has_window_chrome"`
	// RuntimeWatched: some DevTools client has the Runtime domain on in a fresh tab, which pages can
	// detect. This package's tabs never do.
	RuntimeWatched bool     `json:"runtime_watched"`
	Problems       []string `json:"problems,omitempty"`
	Note           string   `json:"note"`
}

const readSigns = `done(JSON.stringify({ua: navigator.userAgent, wd: navigator.webdriver === true, plugins: navigator.plugins ? navigator.plugins.length : 0,
  langs: Array.from(navigator.languages || []), chrome: typeof window.chrome === 'object' && window.chrome !== null}))`

// CheckAt opens a blank tab in the browser at webSocket (recorded in tabs), reads the automation signs
// and closes it.
func CheckAt(ctx context.Context, webSocket string, tabs *cdp.Tabs) (BrowserCheck, error) {
	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	session, err := cdp.Open(checkCtx, webSocket, cdp.Background, tabs)
	if err != nil {
		return BrowserCheck{}, err
	}
	defer session.Close()

	// A tool that attaches to every new tab does so within moments.
	select {
	case <-checkCtx.Done():
		return BrowserCheck{}, checkCtx.Err()
	case <-time.After(600 * time.Millisecond):
	}

	raw, err := session.Tab.MainWorld(checkCtx, readSigns) // read as the page's own scripts see it
	if err != nil {
		return BrowserCheck{}, err
	}

	watched, err := session.Tab.RuntimeWatched(checkCtx)
	if err != nil {
		return BrowserCheck{}, err
	}

	check, err := judgeSigns(raw)
	if err != nil {
		return check, err
	}

	check.RuntimeWatched = watched
	if watched {
		check.Note = "Another DevTools client (a debugger or automation tool) is attached to new tabs and has the Runtime domain on, which anti-bot scripts can detect (runtimeEnableLeak): close it. " + check.Note
	}

	return check, nil
}

func judgeSigns(raw string) (BrowserCheck, error) {
	var signs struct {
		UserAgent string   `json:"ua"`
		Webdriver bool     `json:"wd"`
		Plugins   int      `json:"plugins"`
		Languages []string `json:"langs"`
		Chrome    bool     `json:"chrome"`
	}
	if err := json.Unmarshal([]byte(raw), &signs); err != nil {
		return BrowserCheck{}, err
	}

	check := BrowserCheck{UserAgent: signs.UserAgent, Webdriver: signs.Webdriver, Plugins: signs.Plugins, Languages: signs.Languages, HasChrome: signs.Chrome}
	check.Headless = strings.Contains(strings.ToLower(signs.UserAgent), "headless")

	if check.Webdriver {
		check.Problems = append(check.Problems, "navigator.webdriver is true: the browser was started with automation flags. Close it and start it again without them.")
	}

	if check.Headless {
		check.Problems = append(check.Problems, "the browser runs headless. Close it and start it again in a normal window.")
	}

	if len(check.Languages) == 0 {
		check.Problems = append(check.Problems, "navigator.languages is empty, as in test browsers.")
	}

	if signs.Plugins == 0 {
		check.Problems = append(check.Problems, "no PDF viewer plugin, as in headless or stripped-down browsers.")
	}

	check.OK = len(check.Problems) == 0
	check.Note = "Reports what sites see; nothing is disguised. Its own tabs never turn on the Runtime domain. " +
		"What keeps accounts safe is behaviour: human-paced gaps, daily caps, and pausing a platform on the first warning."

	return check, nil
}
