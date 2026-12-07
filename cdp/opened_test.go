package cdp

import (
	"slices"
	"strings"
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

// The process's end closes the tabs it opened, in use or not, but not tabs it already closed or tabs
// it never opened. Closing a connection does not forget its tabs: another connection on the registry
// closes them.
func TestOpenedTabsClosedWhenTheProcessEnds(t *testing.T) {
	t.Parallel()
	f, _ := pageWorld(t)
	tabs := &Tabs{}
	b, err := Connect(ctxT(t), f.ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	ctx := ctxT(t)
	left, _ := b.NewPage(ctx) // T1: detached after the call
	left.Detach(ctx)
	busy, _ := b.NewTab(ctx, true) // T2: still attached
	done, _ := b.NewTab(ctx, true) // T3: closed by its own work
	done.Close(ctx)
	if _, err := b.Attach(ctx, "USER"); err != nil { // the person's own tab
		t.Fatal(err)
	}
	b.Close()
	b2, err := Connect(ctxT(t), f.ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	before := len(f.calls("Target.closeTarget"))
	CloseOpened(ctx, b2)
	if got := closedIDs(f, before); !slices.Equal(got, []string{"T1", string(busy.TargetID)}) {
		t.Errorf("process end closed %v", got)
	}
	if n := len(CloseOpened(ctx, b2)); n != 0 {
		t.Errorf("a second end closed %d", n)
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
	// a's NewPage: A1 is gone (closed by the person). B1 is alive in b but not in a's target list: it
	// must not be forgotten.
	if o.busy(a, map[target.ID]bool{"A2": true}) {
		t.Error("a busy with no shown tab alive")
	}
	if !o.busy(b, map[target.ID]bool{"B1": true}) {
		t.Error("b's shown tab was forgotten by a's check")
	}
	got := o.take(a)
	slices.Sort(got)
	if !slices.Equal(got, []target.ID{"A1", "A2"}) {
		t.Errorf("a took %v", got)
	}
	// b restarted on the same port: its old tabs are gone, forgotten rather than closed.
	if got := o.take("ws://127.0.0.1:1002/devtools/browser/b2"); len(got) != 0 {
		t.Errorf("the restarted browser took %v", got)
	}
	if got := o.take(b); len(got) != 0 {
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
	got := o.take("ws://127.0.0.1:1001/devtools/browser/a1")
	slices.Sort(got)
	if !slices.Equal(got, []target.ID{"A1", "A2"}) {
		t.Errorf("took %v", got)
	}
	// Another port, or another machine, is another browser.
	o.add("ws://localhost:1001/devtools/browser/a1", "A3", false)
	if got := o.take("ws://127.0.0.1:1002/devtools/browser/a1"); len(got) != 0 {
		t.Errorf("another port took %v", got)
	}
	if got := o.take("ws://192.0.2.7:1001/devtools/browser/a1"); len(got) != 0 {
		t.Errorf("another machine took %v", got)
	}
	// Addresses that do not parse are keys of their own: they never share a host.
	o.add("ws://[a", "U1", false)
	if got := o.take("ws://[b"); len(got) != 0 {
		t.Errorf("another unparsed address took %v", got)
	}
	if got := o.take("ws://[a"); !slices.Equal(got, []target.ID{"U1"}) {
		t.Errorf("unparsed address lost its tab: %v", got)
	}
}

// A browser is keyed by its address with the loopback host spelled one way; an address that does not
// parse is its own key.
func TestBrowserKey(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ ws, want string }{
		{"ws://localhost:9222/devtools/browser/x", "loopback:9222/devtools/browser/x"},
		{"ws://127.0.0.1:9222/devtools/browser/x", "loopback:9222/devtools/browser/x"},
		{"ws://[::1]:9222/devtools/browser/x", "loopback:9222/devtools/browser/x"},
		{"ws://LOCALHOST:9222/devtools/browser/x", "loopback:9222/devtools/browser/x"},
		{"ws://10.0.0.2:9222/devtools/browser/x", "10.0.0.2:9222/devtools/browser/x"},
		{"ws://[a", "ws://[a"},
		{"no-host", "no-host"},
	} {
		if got := browserKey(c.ws); got != c.want {
			t.Errorf("browserKey(%s) = %s, want %s", c.ws, got, c.want)
		}
	}
}

// A tab the browser refuses to close is not reported closed, and is forgotten all the same.
func TestCloseOpenedRefused(t *testing.T) {
	t.Parallel()
	f := newFake(t, refuse("Target.closeTarget", "No target with given id found"))
	b, _ := newTab(t, f)
	if got := CloseOpened(ctxT(t), b); len(got) != 0 {
		t.Errorf("reported closed: %v", got)
	}
	if n := len(f.calls("Target.closeTarget")); n != 1 {
		t.Errorf("%d close attempts", n)
	}
	if got := b.opened.take(b.ws); len(got) != 0 {
		t.Errorf("still recorded: %v", got)
	}
}

// The zero registry loads URLs as they are; NewTabs loads them through its rewrite.
func TestTabsURL(t *testing.T) {
	t.Parallel()
	if got := (&Tabs{}).url("https://a.test/"); got != "https://a.test/" {
		t.Errorf("zero registry: %s", got)
	}
	if got := NewTabs(strings.ToUpper).url("https://a.test/"); got != "HTTPS://A.TEST/" {
		t.Errorf("rewritten: %s", got)
	}
}
