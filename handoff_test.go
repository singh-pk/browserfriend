package browserfriend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/target"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
)

// finish closes the session's tabs and the browser the session started; a parked tab keeps the browser
// open for the person.
func TestHandoffInChrome(t *testing.T) {
	t.Parallel()

	t.Run("parked", func(t *testing.T) {
		t.Parallel()

		session, site := start(t, "session")
		session.function("open", map[string]any{"url": site}, false)
		has(t, "park", session.function("park", map[string]any{}, false), "t1 is the person's now")
		session.function("open", map[string]any{"url": site + "/next"}, false)
		has(t, "finish", session.function("finish", map[string]any{}, false), "the browser stays open")

		if browser.WebSocketURL(session.server.browserConfig()) == "" {
			t.Error("the browser closed with a parked tab open")
		}
	})

	t.Run("released", func(t *testing.T) {
		t.Parallel()

		session, site := start(t)
		session.function("open", map[string]any{"url": site}, false)
		session.function("open", map[string]any{"url": site + "/next"}, false)

		kept, ok := session.server.TargetID("t1")
		closed, _ := session.server.TargetID("t2")

		if _, unknown := session.server.TargetID("t9"); !ok || closed == "" || kept == closed || unknown {
			t.Fatalf("target ids: %q %v, %q, t9 %v", kept, ok, closed, unknown)
		}

		if err := session.server.Release("t9"); err == nil {
			t.Error("released a tab the session does not have")
		}

		if err := session.server.Release("t1"); err != nil {
			t.Fatal(err)
		}

		has(t, "still read", session.code(`return bf.snapshot({tab: "t1"})`, false), "Three books")
		session.server.Close()

		port := session.server.browserConfig().Port
		if !gone(t, port, closed) || !openTargets(t, port)[kept] {
			t.Error("after Close: the released tab should stay open and the other close")
		}
	})

	t.Run("adopted", func(t *testing.T) {
		t.Parallel()

		first, site := start(t)
		first.function("open", map[string]any{"url": site + "/next"}, false)
		handed, _ := first.server.TargetID("t1")

		if err := first.server.Release("t1"); err != nil {
			t.Fatal(err)
		}

		first.server.Close() // as a program restarts, leaving the tab it handed over

		later := newServer(t, first.server.options.Home)
		client := connect(t, later)
		second := &session{t, client, later}
		t.Cleanup(later.Close)

		if _, err := later.Adopt(t.Context(), "no-such-tab"); err == nil {
			t.Error("adopted a tab that is not open")
		}

		id, err := later.Adopt(t.Context(), handed)
		if again, _ := later.Adopt(t.Context(), handed); err != nil || id != "t1" || again != id {
			t.Fatalf("adopt: %q %v, again %q", id, err, again)
		}

		has(t, "read", second.code(`return bf.snapshot({tab: "t1"})`, false), "Second page")
		later.Close()

		if !openTargets(t, later.browserConfig().Port)[handed] {
			t.Error("Close closed the adopted tab, which is the person's")
		}
	})

	t.Run("adopt starts no browser", func(t *testing.T) {
		t.Parallel()

		session, _ := start(t)
		config := session.server.browserConfig()

		if browser.WebSocketURL(config) != "" {
			t.Skip("a browser already runs for this session")
		}

		if _, err := session.server.Adopt(t.Context(), "some-tab"); err == nil || !strings.Contains(err.Error(), "not running") {
			t.Errorf("adopt with no browser: %v", err)
		}

		if browser.WebSocketURL(config) != "" {
			t.Error("adopt started the browser")
		}
	})

	t.Run("windows from a released tab", func(t *testing.T) {
		t.Parallel()

		session, site := start(t)
		session.function("open", map[string]any{"url": site + "/opens"}, false)
		snap := session.code(`return bf.snapshot()`, false)
		released, _ := session.server.TargetID("t1")

		if err := session.server.Release("t1"); err != nil {
			t.Fatal(err)
		}

		port := session.server.browserConfig().Port
		person(t, session.server.browserConfig(), released, "button")

		has(t, "person's window", session.function("press", map[string]any{"key": "End", "tab": "t1"}, false), `"tab":"t1"`)

		if tabs := session.code(`return bf.tabs()`, false); strings.Contains(tabs, "t2") {
			t.Errorf("the person's window joined the session: %s", tabs)
		}

		has(t, "agent's window", session.function("click", map[string]any{"ref": refOf(t, snap, "button: Pop up")}, false), "t1 opened a window: t2")
		agents, _ := session.server.TargetID("t2")
		session.server.Close()

		if !gone(t, port, agents) {
			t.Error("Close left the window the session opened")
		}

		if pages := len(openPageIDs(t, port)); pages != 2 {
			t.Errorf("after Close: %d pages open, want the released tab and the person's window", pages)
		}
	})

	t.Run("nothing left", func(t *testing.T) {
		t.Parallel()

		session, site := start(t, "session")
		session.function("open", map[string]any{"url": site}, false)
		has(t, "finish", session.function("finish", map[string]any{}, false), "closed the session's tabs and the browser")

		if browser.WebSocketURL(session.server.browserConfig()) != "" {
			t.Error("the browser the session started is still open")
		}

		has(t, "after finish", session.function("tabs", map[string]any{}, false), "[]")
	})
}

// openTargets is the ids of the pages open in the browser on port; none when the browser is closed.
func openTargets(t *testing.T, port int) map[string]bool {
	t.Helper()

	open := map[string]bool{}

	response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", port))
	if err != nil {
		return open
	}
	defer response.Body.Close()

	var targets []struct{ ID, Type string }
	if err := json.NewDecoder(response.Body).Decode(&targets); err != nil {
		t.Fatal(err)
	}

	for _, target := range targets {
		open[target.ID] = target.Type == "page"
	}

	return open
}

// gone waits a few seconds for the tab id names to leave the browser at port: closing a tab returns
// before the browser's list drops it.
func gone(t *testing.T, port int, id string) bool {
	t.Helper()

	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if !openTargets(t, port)[id] {
			return true
		}
	}

	return false
}

// person clicks the first element matching css in the tab targetID over a DevTools connection of its own,
// as the person would, and waits for the window it opens.
func person(t *testing.T, config browser.Config, targetID, css string) {
	t.Helper()

	before := len(openPageIDs(t, config.Port))

	connection, err := cdp.Connect(t.Context(), browser.WebSocketURL(config), &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()

	tab, err := connection.Attach(t.Context(), target.ID(targetID))
	if err != nil {
		t.Fatal(err)
	}

	var point []float64
	if err := tab.Eval(t.Context(), "(r => [r.x + r.width / 2, r.y + r.height / 2])(document.querySelector("+cdp.QuoteJS(css)+").getBoundingClientRect())", &point); err != nil || len(point) != 2 {
		t.Fatalf("measure %s: %v %v", css, point, err)
	}

	if err := tab.Click(t.Context(), point[0], point[1]); err != nil {
		t.Fatal(err)
	}

	for deadline := time.Now().Add(5 * time.Second); len(openPageIDs(t, config.Port)) == before; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the person's click opened no window")
		}
	}
}

// openPageIDs is the ids of the pages open in the browser at port.
func openPageIDs(t *testing.T, port int) []string {
	t.Helper()

	var ids []string

	for id, page := range openTargets(t, port) {
		if page {
			ids = append(ids, id)
		}
	}

	return ids
}

// The session keeps at most tabs.max tabs of its own: open closes the one used longest ago. A tab handed
// to the person does not count and is never closed.
func TestTabCapInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t)
	session.code(`return bf.settings({tabs: {max: 2}})`, false)
	session.function("open", map[string]any{"url": site}, false)
	session.function("open", map[string]any{"url": site + "/next"}, false)
	session.code(`return bf.snapshot({tab: "t1"})`, false) // t1 is now used later than t2

	has(t, "third", session.function("open", map[string]any{"url": site + "/opens"}, false), "closed t2 to keep to 2 tabs")

	if err := session.server.Release("t1"); err != nil {
		t.Fatal(err)
	}

	if opened := session.function("open", map[string]any{"url": site + "/next"}, false); strings.Contains(opened, "closed") {
		t.Errorf("a tab handed to the person counted: %s", opened)
	}

	tabs := session.code(`return bf.tabs()`, false)
	has(t, "tabs", tabs, "t1,", "t3,", "t4,")

	if strings.Contains(tabs, "t2,") {
		t.Errorf("tabs: %s", tabs)
	}
}

// A session tab unused for tabs.idle_minutes is closed, and the next result says so; one handed to the
// person stays. With none of its own left and nothing open for the person, the browser it started ends.
func TestIdleTabsInChrome(t *testing.T) {
	t.Parallel()

	later := func() time.Time { return time.Now().Add(11 * time.Minute) }

	t.Run("handed to the person", func(t *testing.T) {
		t.Parallel()

		session, site := start(t)
		session.function("open", map[string]any{"url": site}, false)
		session.function("open", map[string]any{"url": site + "/next"}, false)

		if err := session.server.Release("t2"); err != nil {
			t.Fatal(err)
		}

		session.server.closeIdle(t.Context(), later())

		tabs := session.code(`return bf.tabs()`, false)
		has(t, "note", tabs, "closed t1: unused for 10 minutes", `"tab":"t2"`)

		if strings.Contains(tabs, `"tab":"t1"`) {
			t.Errorf("t1 is still open: %s", tabs)
		}

		if browser.WebSocketURL(session.server.browserConfig()) == "" {
			t.Error("the browser ended with a tab open for the person")
		}
	})

	t.Run("nothing left", func(t *testing.T) {
		t.Parallel()

		session, site := start(t)
		session.function("open", map[string]any{"url": site}, false)
		session.server.closeIdle(t.Context(), later())

		if browser.WebSocketURL(session.server.browserConfig()) != "" {
			t.Error("the browser the session started is still open")
		}

		has(t, "again", session.function("open", map[string]any{"url": site + "/next"}, false), "closed t1: unused for 10 minutes", `"tab":"t2"`)
	})
}
