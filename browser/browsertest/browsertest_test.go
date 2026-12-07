package browsertest

import (
	"context"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// A test browser on a profile of the test's own: the port it answers on, its tabs, and a script run in
// one as the person would. Run with BF_CDP_TEST=1.
func TestHeadlessInChrome(t *testing.T) {
	t.Parallel()
	Require(t)
	if port := Headless(t, t.TempDir()); port == 0 {
		t.Fatal("no port")
	}
	ws := Throwaway(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, ws, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	tab, err := b.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := Pages(ws)
	if _, ok := pages[string(tab.TargetID)]; err != nil || !ok {
		t.Fatalf("pages %v %v", pages, err)
	}
	if err := EvalIn(ws, string(tab.TargetID), `document.title = "set by the person"`); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "set by the person" {
		t.Errorf("title %q %v", title, err)
	}
	if err := EvalIn(ws, "no-such-tab", "1"); err == nil {
		t.Error("a missing tab")
	}
	if exe := Exe(t); exe == "" {
		t.Error("no stand-in executable")
	}
}
