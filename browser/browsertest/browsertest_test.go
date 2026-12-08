package browsertest

import (
	"context"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// A throwaway test browser lists its tabs, and FakeBrowser writes a stand-in executable. Run with
// BF_CDP_TEST=1.
func TestThrowawayInChrome(t *testing.T) {
	t.Parallel()
	Require(t)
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
	if exe := FakeBrowser(t); exe == "" {
		t.Error("no stand-in executable")
	}
}
