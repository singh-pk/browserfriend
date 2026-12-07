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
	// detect. The engine never does.
	RuntimeWatched bool     `json:"runtime_watched"`
	Problems       []string `json:"problems,omitempty"`
	Note           string   `json:"note"`
}

const readSigns = `done(JSON.stringify({ua: navigator.userAgent, wd: navigator.webdriver === true, plugins: navigator.plugins ? navigator.plugins.length : 0,
  langs: Array.from(navigator.languages || []), chrome: typeof window.chrome === 'object' && window.chrome !== null}))`

// CheckBrowser opens a blank tab in the session's browser (starting it when it is not running; the tab
// is recorded in tabs), reads the automation signs and closes it.
func CheckBrowser(ctx context.Context, c Config, tabs *cdp.Tabs) (BrowserCheck, error) {
	ws, err := Ensure(c)
	if err != nil {
		return BrowserCheck{}, err
	}
	return CheckAt(ctx, ws, tabs)
}

// CheckAt is CheckBrowser on the browser at ws, already running.
func CheckAt(ctx context.Context, ws string, tabs *cdp.Tabs) (BrowserCheck, error) {
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	et, err := cdp.Open(tctx, ws, cdp.Background, tabs)
	if err != nil {
		return BrowserCheck{}, err
	}
	defer et.Close()
	// A tool that attaches to every new tab does so within moments.
	select {
	case <-tctx.Done():
		return BrowserCheck{}, tctx.Err()
	case <-time.After(600 * time.Millisecond):
	}
	raw, err := et.Tab.MainWorld(tctx, readSigns) // read as the page's own scripts see it
	if err != nil {
		return BrowserCheck{}, err
	}
	watched, err := et.Tab.RuntimeWatched(tctx)
	if err != nil {
		return BrowserCheck{}, err
	}
	c, err := judgeSigns(raw)
	if err != nil {
		return c, err
	}
	c.RuntimeWatched = watched
	if watched {
		c.Note = "Another DevTools client (a debugger or automation tool) is attached to new tabs and has the Runtime domain on, which anti-bot scripts can detect (runtimeEnableLeak): close it. " + c.Note
	}
	return c, nil
}

func judgeSigns(raw string) (BrowserCheck, error) {
	var v struct {
		UA      string   `json:"ua"`
		WD      bool     `json:"wd"`
		Plugins int      `json:"plugins"`
		Langs   []string `json:"langs"`
		Chrome  bool     `json:"chrome"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return BrowserCheck{}, err
	}
	c := BrowserCheck{UserAgent: v.UA, Webdriver: v.WD, Plugins: v.Plugins, Languages: v.Langs, HasChrome: v.Chrome}
	c.Headless = strings.Contains(strings.ToLower(v.UA), "headless")
	if c.Webdriver {
		c.Problems = append(c.Problems, "navigator.webdriver is true: the browser was started with automation flags. Close it and start it again without them.")
	}
	if c.Headless {
		c.Problems = append(c.Problems, "the browser runs headless. Close it and start it again in a normal window.")
	}
	if len(c.Languages) == 0 {
		c.Problems = append(c.Problems, "navigator.languages is empty, as in test browsers.")
	}
	if v.Plugins == 0 {
		c.Problems = append(c.Problems, "no PDF viewer plugin, as in headless or stripped-down browsers.")
	}
	c.OK = len(c.Problems) == 0
	c.Note = "Reports what sites see; nothing is disguised. The engine's own tabs never turn on the Runtime domain. " +
		"What keeps accounts safe is behaviour: human-paced gaps, daily caps, and pausing a platform on the first warning."
	return c, nil
}
