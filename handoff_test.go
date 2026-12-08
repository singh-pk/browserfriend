package browserfriend

import (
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
