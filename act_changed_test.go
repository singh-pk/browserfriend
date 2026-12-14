package browserfriend

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// click and type say what they added to the page: the cart count that went up, the error under a
// field, the thanks after a form posts to the same page (not its links that only got new refs). A click that moves to another page adds nothing. Run with BF_CDP_TEST=1.
func TestActionsReportChangesInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/next" {
			fmt.Fprint(w, `<!doctype html><title>Next</title><p>Another page</p>`)
			return
		}

		if r.Method == http.MethodPost {
			fmt.Fprint(w, `<!doctype html><title>Joined</title><p>Thanks for joining</p><p><a href="/about">About</a></p>`)
			return
		}

		fmt.Fprint(w, `<!doctype html><title>Shop</title><form method="post"><button>Join</button></form><p id="cart">Cart: 0 items</p><button onclick="cart.textContent = 'Cart: 1 items'">Add to cart</button>
<label>Email <input id="email" oninput="note.textContent = this.value.includes('@') ? '' : 'Enter a valid email'"></label><p id="note"></p>
<a href="/next">Next page</a><p><a href="/about">About</a></p>`)
	}))
	defer site.Close()

	session.function("open", map[string]any{"url": site.URL}, false)
	snap := session.code(`return bf.snapshot()`, false)

	has(t, "click", session.function("click", map[string]any{"ref": refOf(t, snap, "button: Add to cart")}, false), `"changed":["Cart: 1 items"]`)
	has(t, "type", session.function("type", map[string]any{"ref": refOf(t, snap, "textbox: Email"), "text": "ada"}, false), "Enter a valid email", `= \"ada\"`)

	// The form posts to the same address: the About link is there before and after, with another ref.
	joined := session.function("click", map[string]any{"ref": refOf(t, snap, "button: Join")}, false)
	if !strings.Contains(joined, "Thanks for joining") || strings.Contains(joined, "About") {
		t.Errorf("joining reported %s", joined)
	}

	session.function("open", map[string]any{"url": site.URL}, false)
	snap = session.code(`return bf.snapshot()`, false)

	moved := session.function("click", map[string]any{"ref": refOf(t, snap, "Next page")}, false)
	if !strings.Contains(moved, "/next") || strings.Contains(moved, "Another page") {
		t.Errorf("a click to another page reported %s", moved)
	}
}
