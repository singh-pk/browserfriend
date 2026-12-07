package server

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// open takes only http(s) addresses, adding https:// when there is no scheme; it refuses others before
// starting the browser.
func TestOpenRefuses(t *testing.T) {
	s := newServer(t, t.TempDir())
	for _, u := range []string{"", "ftp://example.com", "file:///etc/passwd", "https://"} {
		_, err := s.open(t.Context(), args{URL: u})
		if err == nil || err.Error() != "open takes an http or https address" {
			t.Errorf("open %q: %v", u, err)
		}
	}
}

// The actions against a real (headless) Chrome: typing, picking, clicking, keys, scrolling, history,
// waiting, uploading and closing, with the errors the model sees.
func TestActInChrome(t *testing.T) {
	t.Parallel()
	s, site := start(t)
	s.fn("open", map[string]any{"url": site}, false)
	snap := s.code(`return bf.snapshot({full: true})`, false)
	name, size := refOf(t, snap, "textbox: Name"), refOf(t, snap, "combobox: Size")

	s.fn("type", map[string]any{"ref": name, "text": "Ann"}, false)
	s.fn("type", map[string]any{"ref": name, "text": "Bo", "clear": true}, false)
	has(t, "clear", s.code(`return bf.query({js: "return n.value"})`, false), "Bo")
	s.fn("select", map[string]any{"ref": size, "option": "Large"}, false)
	has(t, "no option", s.fn("select", map[string]any{"ref": size, "option": "Huge"}, true), `no option "Huge"`, `"Small" "Medium" "Large"`)
	has(t, "not a dropdown", s.fn("select", map[string]any{"ref": name, "option": "Large"}, true), "is not a dropdown")
	s.fn("click", map[string]any{"ref": refOf(t, snap, "checkbox: Gift")}, false)
	s.fn("click", map[string]any{"ref": refOf(t, snap, "button: Order")}, false)
	has(t, "form", s.code(`return bf.query({js: "return out.textContent"})`, false), "Bo/Large/true")

	s.fn("click", map[string]any{"ref": name}, false)
	has(t, "press", s.fn("press", map[string]any{"key": "Tab"}, false), `"title":"Shop"`)
	has(t, "focus moved", s.code(`return bf.query({js: "return document.activeElement.id"})`, false), "s")
	has(t, "bad key", s.fn("press", map[string]any{"key": "F13"}, true), "key")

	s.code(`return bf.query({js: "scrollTo(0, 0)"})`, false)
	s.fn("scroll", nil, false)
	has(t, "scrolled", s.code(`return bf.query({js: "return scrollY > 300"})`, false), "true")
	s.fn("scroll", map[string]any{"dy": -5000}, false)
	has(t, "scrolled up", s.code(`return bf.query({js: "return scrollY"})`, false), "0")

	has(t, "wait text", s.fn("wait", map[string]any{"text": "Ready now"}, false), `"title":"Shop"`)
	has(t, "wait ms", s.fn("wait", map[string]any{"ms": 20}, false), `"title":"Shop"`)
	has(t, "wait too long", s.fn("wait", map[string]any{"ms": 30001}, true), "ms")

	cv := filepath.Join(t.TempDir(), "cv.txt")
	if err := os.WriteFile(cv, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	up := fmt.Sprintf(`const ref = bf.query({js: "return ref(f)"}); bf.upload({ref, files: [%q]}); return bf.query({js: "return f.files[0].name"})`, cv)
	has(t, "upload", s.code(up, false), "cv.txt")
	s.fn("upload", map[string]any{"ref": "e999", "files": []string{cv}}, true)

	has(t, "link", s.fn("click", map[string]any{"ref": refOf(t, snap, "Next page")}, false), `"title":"Next"`)
	has(t, "stale ref", s.fn("click", map[string]any{"ref": "e2"}, true), "not on the page now")
	has(t, "back", s.fn("back", nil, false), `"title":"Shop"`)
	has(t, "tabs", s.code(`return bf.tabs()`, false), "t1", "Shop")
	snap = s.code(`return bf.snapshot({full: true})`, false)
	has(t, "submit", s.fn("type", map[string]any{"ref": refOf(t, snap, "textbox: Name"), "text": "Cy", "submit": true}, false), `"title":"Next"`)

	has(t, "close without a tab", s.fn("close", nil, true), "tab")
	has(t, "close unknown", s.fn("close", map[string]any{"tab": "t9"}, true), "there is no tab t9")
	has(t, "close", s.fn("close", map[string]any{"tab": "t1"}, false), "closed t1")
	has(t, "no tab", s.code(`return bf.snapshot()`, true), "no tab is open")
	has(t, "close again", s.fn("close", map[string]any{"tab": "t1"}, true), "there is no tab t1")
}
