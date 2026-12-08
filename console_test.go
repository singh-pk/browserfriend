package browserfriend

import (
	"testing"

	"github.com/singh-pk/browserfriend/browser"
)

// With features.console on: the browser keeps a console log, the next result notes a page's uncaught
// error, and console() lists what pages printed since its last call.
func TestConsoleInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t, "console")
	has(t, "before any page", session.function("console", map[string]any{}, false), "[]")

	opened := session.code(`bf.open({url: "`+site+`/logs"}); bf.wait({ms: 300}); return "opened"`, false)
	has(t, "note", opened, "console: uncaught errors: 1")

	has(t, "console", session.function("console", map[string]any{}, false), "hello 42", "careful", "Uncaught Error: broken", site+"/logs:1")
	has(t, "again", session.function("console", map[string]any{}, false), "[]")
}

// uncaughtErrors counts only uncaught errors.
func TestUncaughtErrors(t *testing.T) {
	t.Parallel()

	messages := []browser.Message{{Text: "Uncaught TypeError: x"}, {Text: "hello"}, {Text: "Uncaught (in promise) Error: y"}, {Text: "an Uncaught word"}}
	if got := uncaughtErrors(messages); got != 2 {
		t.Errorf("counted %d, want 2", got)
	}
}
