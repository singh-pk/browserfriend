package browser

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/chromedp/cdproto/target"

	"github.com/singh-pk/browserfriend/cdp"
)

// FinishResult is what Finish closed.
type FinishResult struct {
	TabsClosed    int    `json:"tabs_closed"`
	BrowserClosed bool   `json:"browser_closed"`
	BrowserKept   string `json:"browser_kept,omitempty"` // why the browser stays open
}

// Finish ends the engine's use of the session's browser when its work is done. It closes the tabs
// in tabs (the session's registry) that were left open (at the end of a run, ending false), or every
// one of them, in use or not (when the process ends, ending true). Tabs parked for the person stay,
// whether or not they were released from tabs, and so does every tab the engine did not open. Then it
// closes the browser itself, but only when the engine started it for its own work and nothing in it is
// for the person: no parked tab and no page other than a blank or new tab page. A browser the person
// opened (Start) stays. Closing keeps the profile, so every sign-in is still there next time. It never
// touches a browser the session did not start.
//
// Give each session its own *cdp.Tabs. A registry shared by sessions is harmless (it keeps each tab
// with the browser it was opened in, so Finish on one session never takes or closes another's tabs),
// but one per session is the simplest to reason about.
func Finish(c Config, tabs *cdp.Tabs, parked []string, ending bool) FinishResult {
	var res FinishResult
	if c.validateUse() != nil {
		return res
	}
	defer c.lock().unlock()
	r := IsRunning(c)
	if !r.Running || !ownedWS(c, r.ws) {
		return res
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, r.ws, tabs)
	if err != nil {
		return res
	}
	defer b.Close()
	for _, id := range parked { // a parked tab is the person's even when it was not released
		b.Release(target.ID(id))
	}
	var closed []target.ID
	if ending {
		closed = cdp.CloseOpened(ctx, b)
	} else {
		closed = cdp.CloseLeftOpen(ctx, b)
	}
	res.TabsClosed = len(closed)
	if rec, auto := readSession(c); rec != r.ws || !auto {
		res.BrowserKept = "the person opened it"
		return res
	}
	pages, err := b.Pages(ctx)
	if err != nil {
		res.BrowserKept = "could not list its tabs"
		return res
	}
	for _, id := range closed { // closeTarget can return before the tab leaves the list
		delete(pages, string(id))
	}
	if why := forPerson(pages, parked); why != "" {
		res.BrowserKept = why
		return res
	}
	b.Close()
	if err := closeLocked(c); err != nil {
		res.BrowserKept = err.Error()
		return res
	}
	res.BrowserClosed = true
	return res
}

// forPerson says why the browser's open pages keep it open ("" when none does): a tab parked for the
// person, or any page that is not blank, which the person may be reading or signing in on.
func forPerson(pages map[string]string, parked []string) string {
	for id, u := range pages {
		if slices.Contains(parked, id) {
			return "a check waits for the person in it"
		}
		if !blankPage(u) {
			return "a page is open in it"
		}
	}
	return ""
}

func blankPage(u string) bool {
	if u == "" || u == "about:blank" {
		return true
	}
	for _, p := range []string{"chrome://newtab", "chrome://new-tab-page", "chrome-search://", "edge://newtab", "brave://newtab"} {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}
