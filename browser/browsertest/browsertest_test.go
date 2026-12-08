package browsertest

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// A throwaway test browser lists the tab it opened, EvalIn acts in that tab, and FakeBrowser writes a
// stand-in executable that passes its flags on. Run with BF_CDP_TEST=1.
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

	pages, err := Pages(webSocket)
	if _, ok := pages[string(tab.TargetID)]; err != nil || !ok {
		t.Fatalf("pages %v %v", pages, err)
	}

	if err := EvalIn(webSocket, string(tab.TargetID), `document.title = "acted"`); err != nil {
		t.Fatal(err)
	}

	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "acted" {
		t.Errorf("title after EvalIn %q, %v", title, err)
	}

	script, err := os.ReadFile(FakeBrowser(t, "--host-resolver-rules=MAP it's.test 127.0.0.1:1"))
	if err != nil || !strings.Contains(string(script), ` --headless=new '--host-resolver-rules=MAP it'\''s.test 127.0.0.1:1' "$@"`) {
		t.Errorf("stand-in script %q, %v", script, err)
	}
}
