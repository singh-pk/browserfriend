package browserfriend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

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

		open := openTargets(t, session.server.browserConfig().Port)
		if !open[kept] || open[closed] {
			t.Errorf("after Close: released tab open %v, other tab open %v", open[kept], open[closed])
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
