package cdp

import (
	"slices"
	"testing"

	"github.com/chromedp/cdproto/target"
)

// closedIDs lists the tabs closed after the first skip closes, sorted.
func closedIDs(f *fakeChrome, skip int) []string {
	var out []string
	for _, m := range f.calls("Target.closeTarget")[skip:] {
		out = append(out, m.Params["targetId"].(string))
	}
	slices.Sort(out)
	return out
}

// The run's end closes the tabs the engine left open between calls and adopted popups, not tabs still
// in use, tabs it already closed, tabs handed to the person, or tabs it never opened; the process's end
// closes the ones still in use too.
func TestOpenedTabsClosedWhenWorkEnds(t *testing.T) {
	t.Parallel()
	f, _ := pageWorld(t)
	b := connect(t, f)
	ctx := ctxT(t)

	left, _ := b.NewPage(ctx) // T1: a tab opened for later, detached after the call
	left.Detach(ctx)
	busy, _ := b.NewTab(ctx, true) // T2: a harvest tab, still attached
	done, _ := b.NewTab(ctx, true) // T3: closed by its own work
	done.Close(ctx)
	parked, _ := b.NewPage(ctx) // T4: a form parked for the person
	parked.Detach(ctx)
	b.Release(parked.TargetID)
	again, _ := b.NewPage(ctx) // T5: attached twice, detached once: still in use
	if _, err := b.Attach(ctx, again.TargetID); err != nil {
		t.Fatal(err)
	}
	again.Detach(ctx)
	if _, err := b.Attach(ctx, "USER"); err != nil { // the person's own tab
		t.Fatal(err)
	}
	b.Adopt("POPUP")

	before := len(f.calls("Target.closeTarget"))
	if n := len(CloseLeftOpen(ctx, b)); n != 2 {
		t.Errorf("closed %d left-open tabs, want 2", n)
	}
	if got := closedIDs(f, before); !slices.Equal(got, []string{"POPUP", "T1"}) {
		t.Errorf("run end closed %v", got)
	}

	// Ending the process closes what is still in use.
	before = len(f.calls("Target.closeTarget"))
	CloseOpened(ctx, b)
	if got := closedIDs(f, before); !slices.Equal(got, []string{string(busy.TargetID), "T5"}) {
		t.Errorf("process end closed %v", got)
	}
	if n := len(CloseOpened(ctx, b)); n != 0 {
		t.Errorf("a second end closed %d", n)
	}
}

// Closing the connection lets go of its tabs: they count as left open, not in use.
func TestClosingTheConnectionLetsGoOfTabs(t *testing.T) {
	t.Parallel()
	f, _ := pageWorld(t)
	tabs := &Tabs{}
	b, err := Connect(ctxT(t), f.ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.NewPage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	b.Close()
	b2, err := Connect(ctxT(t), f.ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	if n := len(CloseLeftOpen(ctxT(t), b2)); n != 1 {
		t.Errorf("closed %d after the connection closed, want 1", n)
	}
}

// One registry shared by two browsers (two sessions): each connection takes, closes and checks only its
// own browser's tabs, and a tab of a browser that restarted at the same address is forgotten.
func TestTabsSharedByBrowsers(t *testing.T) {
	t.Parallel()
	const a, b = "ws://127.0.0.1:1001/devtools/browser/a1", "ws://127.0.0.1:1002/devtools/browser/b1"
	o := &Tabs{}
	o.add(a, "A1", true)
	o.add(a, "A2", false)
	o.add(b, "B1", true)
	o.add(b, "B2", false)
	if !o.attach("B2") {
		t.Fatal("B2 not ours")
	}
	// a's NewPage: A1 is gone (closed by the person). B1 is alive in b but not in a's target list: it
	// must not be forgotten.
	if o.busy(a, map[target.ID]bool{"A2": true}) {
		t.Error("a busy with no shown tab alive")
	}
	if !o.busy(b, map[target.ID]bool{"B1": true}) {
		t.Error("b's shown tab was forgotten by a's check")
	}
	got := o.take(a, true)
	slices.Sort(got)
	if !slices.Equal(got, []target.ID{"A1", "A2"}) {
		t.Errorf("a took %v", got)
	}
	if got := o.take(b, false); !slices.Equal(got, []target.ID{"B1"}) {
		t.Errorf("b's left-open tabs: %v (B2 is in use)", got)
	}
	// b restarted on the same port: its old tab is gone, forgotten rather than closed.
	if got := o.take("ws://127.0.0.1:1002/devtools/browser/b2", true); len(got) != 0 {
		t.Errorf("the restarted browser took %v", got)
	}
	if got := o.take(b, true); len(got) != 0 {
		t.Errorf("a forgotten tab came back: %v", got)
	}
}

// One browser reached under two spellings of the loopback address (localhost, 127.0.0.1, [::1]) is
// one browser: its tabs are closed whichever spelling the closing connection used.
func TestTabsLoopbackSpellings(t *testing.T) {
	t.Parallel()
	o := &Tabs{}
	o.add("ws://localhost:1001/devtools/browser/a1", "A1", true)
	o.add("ws://[::1]:1001/devtools/browser/a1", "A2", false)
	if !o.busy("ws://127.0.0.1:1001/devtools/browser/a1", map[target.ID]bool{"A1": true}) {
		t.Error("a shown tab opened through localhost was not seen through 127.0.0.1")
	}
	got := o.take("ws://127.0.0.1:1001/devtools/browser/a1", true)
	slices.Sort(got)
	if !slices.Equal(got, []target.ID{"A1", "A2"}) {
		t.Errorf("took %v", got)
	}
	// Another port, or another machine, is another browser.
	o.add("ws://localhost:1001/devtools/browser/a1", "A3", false)
	if got := o.take("ws://127.0.0.1:1002/devtools/browser/a1", true); len(got) != 0 {
		t.Errorf("another port took %v", got)
	}
	if got := o.take("ws://192.0.2.7:1001/devtools/browser/a1", true); len(got) != 0 {
		t.Errorf("another machine took %v", got)
	}
	// Addresses that do not parse are keys of their own: they never share a host.
	o.add("ws://[a", "U1", false)
	if got := o.take("ws://[b", true); len(got) != 0 {
		t.Errorf("another unparsed address took %v", got)
	}
	if got := o.take("ws://[a", true); !slices.Equal(got, []target.ID{"U1"}) {
		t.Errorf("unparsed address lost its tab: %v", got)
	}
	for ws, want := range map[string]string{
		"ws://localhost:9222/devtools/browser/x": "loopback:9222/devtools/browser/x",
		"ws://127.0.0.1:9222/devtools/browser/x": "loopback:9222/devtools/browser/x",
		"ws://[::1]:9222/devtools/browser/x":     "loopback:9222/devtools/browser/x",
		"ws://LOCALHOST:9222/devtools/browser/x": "loopback:9222/devtools/browser/x",
		"ws://10.0.0.2:9222/devtools/browser/x":  "10.0.0.2:9222/devtools/browser/x",
	} {
		if got := browserKey(ws); got != want {
			t.Errorf("browserKey(%s) = %s, want %s", ws, got, want)
		}
	}
}
