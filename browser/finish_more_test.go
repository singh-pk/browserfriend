package browser

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// engineTabs opens n tabs in the fake browser through a registry of their own and leaves them open
// (the connection dropped), as a run that ended does.
func engineTabs(t *testing.T, f *fakeBrowser, n int) (*cdp.Tabs, []string) {
	t.Helper()
	tabs := &cdp.Tabs{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, f.ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for range n {
		tab, err := b.NewTab(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, string(tab.TargetID))
	}
	b.Close()
	f.reset()
	return tabs, ids
}

// closedTabs lists the tabs Target.closeTarget was sent for.
func (f *fakeBrowser) closedTabs() []string {
	var ids []string
	for _, p := range f.paramsOf("Target.closeTarget") {
		id, _ := p["targetId"].(string)
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// reset forgets the calls so far.
func (f *fakeBrowser) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.methods, f.params = nil, nil
}

// Finish closes only the tabs the engine opened: the person's own pages stay, open in the same browser.
func TestFinishKeepsOtherTabs(t *testing.T) {
	t.Parallel()
	for _, ending := range []bool{false, true} {
		f := newFakeBrowser(t)
		cfg := f.config(tempConfig(t))
		recordSession(cfg, f.ws, true)
		tabs, ids := engineTabs(t, f, 2)
		f.mu.Lock()
		f.pages["P1"] = "https://mail.example.com/"
		f.pages["P2"] = "about:blank"
		f.mu.Unlock()
		r := Finish(cfg, tabs, nil, ending)
		if got := f.closedTabs(); !slices.Equal(got, ids) || r.TabsClosed != 2 {
			t.Errorf("ending %v: closed %v, want %v: %+v", ending, got, ids, r)
		}
		if r.BrowserClosed || r.BrowserKept != "a page is open in it" {
			t.Errorf("ending %v: browser with the person's page: %+v", ending, r)
		}
	}
}

// A browser the session does not own is left alone even when the registry holds tabs in it: none is
// closed, nothing is asked.
func TestFinishNotOwnedWithTabs(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	cfg := f.config(tempConfig(t))
	tabs, _ := engineTabs(t, f, 2)
	if r := Finish(cfg, tabs, nil, true); r != (FinishResult{}) || len(f.methodsCalled()) != 0 {
		t.Errorf("finish on a browser it does not own: %+v, calls %v", r, f.methodsCalled())
	}
	recordSession(cfg, "ws://127.0.0.1:1/devtools/browser/an-earlier-launch", true)
	if r := Finish(cfg, tabs, nil, true); r != (FinishResult{}) || len(f.methodsCalled()) != 0 {
		t.Errorf("finish after another launch was recorded: %+v, calls %v", r, f.methodsCalled())
	}
}

// The session's browser started by hand (recognised by its profile's DevToolsActivePort) while the
// session file still names an earlier engine launch: the stale "auto" mark does not make Finish close
// it, though the engine's own tabs in it go.
func TestFinishStaleAutoRecord(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	cfg := f.config(tempConfig(t))
	recordSession(cfg, "ws://127.0.0.1:"+itoa(f.port)+"/devtools/browser/an-earlier-launch", true)
	os.MkdirAll(cfg.ProfileDir, 0o700)
	os.WriteFile(filepath.Join(cfg.ProfileDir, "DevToolsActivePort"), []byte(itoa(f.port)+"\n/devtools/browser/0b6c1f2e-1234\n"), 0o600)
	tabs, ids := engineTabs(t, f, 1)
	r := Finish(cfg, tabs, nil, true)
	if r.BrowserClosed || f.called("Browser.close") || r.BrowserKept != "the person opened it" {
		t.Errorf("hand-started browser: %+v", r)
	}
	if got := f.closedTabs(); !slices.Equal(got, ids) {
		t.Errorf("closed %v, want %v", got, ids)
	}
}

// ending false closes only tabs left open between calls; a tab a connection still works in stays until
// the process ends (ending true), when every tab of the registry goes.
func TestFinishEnding(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	cfg := f.config(tempConfig(t))
	recordSession(cfg, f.ws, false) // the person's: only tabs are in question
	tabs, left := engineTabs(t, f, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, f.ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	working, err := b.NewTab(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	f.reset()
	if r := Finish(cfg, tabs, nil, false); !slices.Equal(f.closedTabs(), left) || r.TabsClosed != 1 {
		t.Errorf("end of a run closed %v, want %v: %+v", f.closedTabs(), left, r)
	}
	f.reset()
	if r := Finish(cfg, tabs, nil, true); !slices.Equal(f.closedTabs(), []string{string(working.TargetID)}) || r.TabsClosed != 1 {
		t.Errorf("end of the process closed %v, want %s: %+v", f.closedTabs(), working.TargetID, r)
	}
}

// A tab parked for the person stays even when the caller did not release it from the registry; the
// browser stays for it.
func TestFinishParkedNotReleased(t *testing.T) {
	t.Parallel()
	for _, ending := range []bool{false, true} {
		f := newFakeBrowser(t)
		cfg := f.config(tempConfig(t))
		recordSession(cfg, f.ws, true)
		tabs, ids := engineTabs(t, f, 2)
		r := Finish(cfg, tabs, ids[:1], ending)
		if got := f.closedTabs(); !slices.Equal(got, ids[1:]) {
			t.Errorf("ending %v: closed %v, want only %v", ending, got, ids[1:])
		}
		if r.BrowserClosed || r.BrowserKept != "a check waits for the person in it" {
			t.Errorf("ending %v: %+v", ending, r)
		}
	}
}

// A tab Finish just closed can still be listed a moment later (Chrome removes it asynchronously): it
// does not keep the browser open, whatever page it was on.
func TestFinishIgnoresJustClosedTabs(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	cfg := f.config(tempConfig(t))
	recordSession(cfg, f.ws, true)
	tabs, ids := engineTabs(t, f, 1)
	f.mu.Lock()
	f.pages[ids[0]] = "https://example.com/the-engine-was-here" // the fake keeps listing it after closeTarget
	f.mu.Unlock()
	if r := Finish(cfg, tabs, nil, true); !r.BrowserClosed || r.TabsClosed != 1 {
		t.Errorf("finish: %+v", r)
	}
}
