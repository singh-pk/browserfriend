package browsertest

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// A throwaway test browser lists the tab it opened, and FakeBrowser writes a stand-in executable. Run with
// BF_CDP_TEST=1.
func TestThrowawayInChrome(t *testing.T) {
	t.Parallel()
	Require(t)

	webSocket := Throwaway(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	connection, err := cdp.Connect(ctx, webSocket, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()

	tab, err := connection.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}

	targets, err := connection.Targets(ctx)
	if err != nil || !slices.ContainsFunc(targets, func(target cdp.Target) bool { return target.ID == tab.TargetID }) {
		t.Fatalf("targets %v %v", targets, err)
	}

	if executable := FakeBrowser(t); executable == "" {
		t.Error("no stand-in executable")
	}
}
