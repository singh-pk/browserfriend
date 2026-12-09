package browserfriend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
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

		if err := session.server.Release("t1"); err != nil {
			t.Fatal(err)
		}

		clicked := session.function("click", map[string]any{"ref": refOf(t, snap, "button: Pop up")}, false)
		if strings.Contains(clicked, "opened a window") {
			t.Errorf("a window from the person's tab joined the session:\n%s", clicked)
		}

		if tabs := session.code(`return bf.tabs()`, false); strings.Contains(tabs, "t2") {
			t.Errorf("tabs: %s", tabs)
		}

		session.server.Close()

		pages := 0

		for _, page := range openTargets(t, session.server.browserConfig().Port) {
			if page {
				pages++
			}
		}

		if pages != 2 {
			t.Errorf("after Close: %d pages open, want the released tab and its window", pages)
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
