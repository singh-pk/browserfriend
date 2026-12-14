package browserfriend

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// In a frame from another site, with the page's own field focused first, select picks an option and
// type and click work; query runs in the frame when given its ref, and deep() reaches closed shadow
// roots, on the page and in the frame, with refs that click takes. Run with BF_CDP_TEST=1.
func TestQueryFramesAndClosedRootsInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)

	closed := `<price-tag>%s</price-tag><script>customElements.define('price-tag', class extends HTMLElement { connectedCallback() {
const root = this.attachShadow({ mode: 'closed' }); root.innerHTML = '<span class=price>' + this.textContent + '</span> <button onclick="this.textContent = \'Kept\'">Keep</button>'; } })</script>`

	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<!doctype html><label>Name <input id=who></label> <label>Size <select id=size><option>Small</option><option>Large</option></select></label>
<button onclick="document.body.insertAdjacentHTML('beforeend', '<p>Sent ' + who.value + '/' + size.value + '</p>')">Send</button>`+closed, "$9")
	}))
	defer inner.Close()

	other := strings.Replace(inner.URL, "127.0.0.1", "localhost", 1)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<!doctype html><title>Frames</title><input aria-label=Search>`+closed+`<iframe src="`+other+`" style="width: 500px; height: 200px"></iframe>`, "$5")
	}))
	defer site.Close()

	session.function("open", map[string]any{"url": site.URL}, false)
	// Before any snapshot, which hands closed roots over too.
	has(t, "page", session.function("query", map[string]any{"js": `return deep('.price').map(e => e.textContent)`}, false), `$5`)

	snap := session.code(`return bf.snapshot({full: true})`, false)
	frame := strings.Split(refOf(t, snap, "combobox: Size"), ".")[0]

	session.function("type", map[string]any{"ref": refOf(t, snap, "textbox: Search"), "text": "x"}, false)
	session.function("select", map[string]any{"ref": refOf(t, snap, "combobox: Size"), "option": "Large"}, false)
	session.function("type", map[string]any{"ref": refOf(t, snap, "textbox: Name"), "text": "Ann"}, false)
	has(t, "send", session.function("click", map[string]any{"ref": refOf(t, snap, "button: Send")}, false), "Sent Ann/Large")

	inFrame := session.function("query", map[string]any{"frame": frame, "js": `return { prices: deep('.price').map(e => e.textContent), keep: ref(deep('button')[1]), plain: document.querySelectorAll('.price').length, root: !!shadow(document.querySelector('price-tag')) }`}, false)
	has(t, "frame", inFrame, `$9`, `"plain":0`, `"root":true`, `"keep":"`+frame+`.e`)

	keep := inFrame[strings.Index(inFrame, `"keep":"`)+8:]
	keep = keep[:strings.Index(keep, `"`)]
	has(t, "keep", session.function("click", map[string]any{"ref": keep}, false), "Kept")

	if out := session.function("query", map[string]any{"frame": "e999", "js": `return 1`}, true); !strings.Contains(out, "not a frame") {
		t.Errorf("a missing frame gave %s", out)
	}
}
