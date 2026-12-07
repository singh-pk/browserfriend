package page

import (
	"context"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/cdp"
)

// chromeTab opens a tab in a throwaway headless Chrome; the browser goes away when the test ends, and
// ctx expires a minute and a half after the call. Callers check browsertest.Require first.
func chromeTab(t *testing.T) (context.Context, *cdp.Tab) {
	t.Helper()
	ws := browsertest.Throwaway(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	b, err := cdp.Connect(ctx, ws, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	b.SetTiming(cdp.Timing{Pace: 0.05, InputAckMs: 8000})
	t.Cleanup(func() { b.Close() })
	tab, err := b.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, tab
}
