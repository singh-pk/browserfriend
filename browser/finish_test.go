package browser

import (
	"testing"

	"github.com/singh-pk/browserfriend/cdp"
)

// Open pages keep the browser open when one is parked for the person or is anything but blank.
func TestForPerson(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		pages  map[string]string
		parked []string
		keep   bool
	}{
		{"no pages", nil, nil, false},
		{"blank and new tab pages", map[string]string{"A": "about:blank", "B": "chrome://newtab/", "C": "chrome://new-tab-page/", "D": ""}, nil, false},
		{"a parked form", map[string]string{"A": "about:blank", "F": "https://forms.example.com/acme/1"}, []string{"F"}, true},
		{"a parked tab that went blank", map[string]string{"F": "about:blank"}, []string{"F"}, true},
		{"a page the person reads", map[string]string{"A": "https://example.com/feed/"}, nil, true},
		{"a parked check elsewhere", map[string]string{"A": "about:blank"}, []string{"F"}, false},
	} {
		if got := forPerson(c.pages, c.parked) != ""; got != c.keep {
			t.Errorf("%s: keep %v, want %v", c.name, got, c.keep)
		}
	}
}

// Finish closes a browser the engine started for its own work once nothing in it is for the person,
// and never one the person opened, one with a parked check or a page open, or one it did not start.
func TestFinish(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		recorded   bool
		auto       bool
		pages      map[string]string
		parked     []string
		wantClosed bool
	}{
		{"started for the engine, idle", true, true, map[string]string{"A": "about:blank"}, nil, true},
		{"opened for the person", true, false, nil, nil, false},
		{"a check waits", true, true, map[string]string{"F": "https://forms.example.com/acme/2"}, []string{"F"}, false},
		{"a page is open", true, true, map[string]string{"A": "https://mail.example.com/"}, nil, false},
		{"not started by the session", false, true, nil, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeBrowser(t)
			f.pages = c.pages
			cfg := f.config(tempConfig(t))
			if c.recorded {
				recordSession(cfg, f.ws, c.auto)
			}
			r := Finish(cfg, &cdp.Tabs{}, c.parked, false)
			if r.BrowserClosed != c.wantClosed || f.called("Browser.close") != c.wantClosed {
				t.Errorf("closed %v (Browser.close sent %v), want %v: %+v", r.BrowserClosed, f.called("Browser.close"), c.wantClosed, r)
			}
			if !c.wantClosed && c.recorded && r.BrowserKept == "" {
				t.Errorf("kept without a reason: %+v", r)
			}
			if !c.recorded && len(f.methods) != 0 {
				t.Errorf("talked to a browser it did not start: %v", f.methods)
			}
		})
	}
}
