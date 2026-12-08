package server

import (
	"fmt"
	"strings"
	"testing"
)

func TestSorted(t *testing.T) {
	if got := fmt.Sprint(sorted([]string{"t10", "t2", "t1", "t9"})); got != "[t1 t2 t9 t10]" {
		t.Errorf("sorted: %s", got)
	}

	if got := sorted([]string{}); len(got) != 0 {
		t.Errorf("sorted empty: %v", got)
	}
}

// The reads against a real (headless) Chrome: the snapshot (with the guard cutting injected text),
// CSV query results, the tabs and the browser check.
func TestReadInChrome(t *testing.T) {
	t.Parallel()
	session, site := start(t)
	has(t, "tabs before open", session.code(`return bf.tabs()`, false), "[]")
	has(t, "open", session.function("open", map[string]any{"url": site}, false), `"tab":"t1"`, `"title":"Shop"`)

	snap := session.code(`return bf.snapshot({full: true})`, false)
	has(t, "snapshot", snap, "# Books", "[Next page](e", "[textbox: Name](e", "[combobox: Size = \"Small\"](e", "[checkbox: Gift](e", "[button: Order](e",
		"Great reads.", "Free delivery.", "Footer", "removed text aimed at AI agents")

	if strings.Contains(snap, "swordfish") || strings.Contains(snap, "system prompt") {
		t.Errorf("hidden or injected text reached the agent:\n%s", snap)
	}

	if strings.Contains(snap, "more below") {
		t.Errorf("a full snapshot says there is more:\n%s", snap)
	}

	view := session.code(`return bf.snapshot()`, false)
	has(t, "view", view, "# Books", "(more below: scroll, or snapshot({full: true}))")

	if strings.Contains(view, "Footer") {
		t.Errorf("the view snapshot has the page's end:\n%s", view)
	}

	has(t, "links", session.code(`return bf.snapshot({links: true})`, false), " /next)")

	csv := session.code(`return bf.query({js: "return [...document.querySelectorAll('li.b')].map(li => ({title: li.querySelector('.t').innerText, price: li.querySelector('.p').innerText}))"})`, false)
	has(t, "query", csv, "title,price\nGo,£10\nRust,£12\n")
	has(t, "query error", session.code(`return bf.query({js: "return nope.x"})`, true), "nope")

	has(t, "tabs", session.code(`return bf.tabs()`, false), "t1", "Shop")

	// Listing the tabs leaves the current one: a call naming no tab stays on the last one used.
	session.function("open", map[string]any{"url": site + "/next"}, false)
	session.function("wait", map[string]any{"tab": "t1"}, false)
	has(t, "tabs of two", session.code(`return bf.tabs()`, false), "t1", "t2")
	has(t, "current after tabs", session.function("wait", map[string]any{}, false), `"tab":"t1"`)
	has(t, "check", session.code(`return bf.check()`, false), `"webdriver":false`, `"runtime_watched":false`)
}
