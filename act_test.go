package browserfriend

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
)

// open takes only http(s) addresses, adding https:// when there is no scheme; it refuses others before
// starting the browser.
func TestOpenRefuses(t *testing.T) {
	server := newServer(t, t.TempDir())
	for _, address := range []string{"", "ftp://example.com", "file:///etc/passwd", "https://"} {
		_, err := server.open(t.Context(), args{URL: address})
		if err == nil || err.Error() != "open takes an http or https address" {
			t.Errorf("open %q: %v", address, err)
		}
	}
}

// The actions against a real (headless) Chrome: typing, picking, clicking, keys, scrolling, history,
// waiting, uploading and closing, with the errors the model sees.
func TestActInChrome(t *testing.T) {
	t.Parallel()
	session, site := start(t)
	session.function("open", map[string]any{"url": site}, false)
	snap := session.code(`return bf.snapshot({full: true})`, false)
	name, size := refOf(t, snap, "textbox: Name"), refOf(t, snap, "combobox: Size")

	session.function("type", map[string]any{"ref": name, "text": "Ann"}, false)
	session.function("type", map[string]any{"ref": name, "text": "Bo", "clear": true}, false)
	has(t, "clear", session.code(`return bf.query({js: "return n.value"})`, false), "Bo")
	session.function("select", map[string]any{"ref": size, "option": "Large"}, false)
	has(t, "no option", session.function("select", map[string]any{"ref": size, "option": "Huge"}, true), `no option "Huge"`, `["Small","Medium","Large"]`)
	has(t, "not a dropdown", session.function("select", map[string]any{"ref": name, "option": "Large"}, true), "is not a dropdown")
	session.function("click", map[string]any{"ref": refOf(t, snap, "checkbox: Gift")}, false)
	session.function("click", map[string]any{"ref": refOf(t, snap, "button: Order")}, false)
	has(t, "form", session.code(`return bf.query({js: "return out.textContent"})`, false), "Bo/Large/true")

	session.function("click", map[string]any{"ref": name}, false)
	has(t, "press", session.function("press", map[string]any{"key": "Tab"}, false), `"title":"Shop"`)
	has(t, "focus moved", session.code(`return bf.query({js: "return document.activeElement.id"})`, false), "s")
	has(t, "bad key", session.function("press", map[string]any{"key": "F13"}, true), "key")

	session.code(`return bf.query({js: "scrollTo(0, 0)"})`, false)
	session.function("scroll", nil, false)
	has(t, "scrolled", session.code(`return bf.query({js: "return scrollY > 300"})`, false), "true")
	session.function("scroll", map[string]any{"dy": -5000}, false)
	has(t, "scrolled up", session.code(`return bf.query({js: "return scrollY"})`, false), "0")

	has(t, "wait text", session.function("wait", map[string]any{"text": "Ready now"}, false), `"title":"Shop"`)
	has(t, "wait ms", session.function("wait", map[string]any{"ms": 20}, false), `"title":"Shop"`)
	has(t, "wait too long", session.function("wait", map[string]any{"ms": 30001}, true), "ms")

	cv := filepath.Join(t.TempDir(), "cv.txt")
	if err := os.WriteFile(cv, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	program := fmt.Sprintf(`const ref = bf.query({js: "return ref(f)"}); bf.upload({ref, files: [%q]}); return bf.query({js: "return f.files[0].name"})`, cv)
	has(t, "upload", session.code(program, false), "cv.txt")
	session.function("upload", map[string]any{"ref": "e999", "files": []string{cv}}, true)

	has(t, "link", session.function("click", map[string]any{"ref": refOf(t, snap, "Next page")}, false), `"title":"Next"`)
	has(t, "stale ref", session.function("click", map[string]any{"ref": "e2"}, true), "not on the page now")
	has(t, "back", session.function("back", nil, false), `"title":"Shop"`)
	has(t, "tabs", session.code(`return bf.tabs()`, false), "t1", "Shop")
	snap = session.code(`return bf.snapshot({full: true})`, false)
	has(t, "submit", session.function("type", map[string]any{"ref": refOf(t, snap, "textbox: Name"), "text": "Cy", "submit": true}, false), `"title":"Next"`)

	has(t, "close without a tab", session.function("close", nil, true), "tab")
	has(t, "close unknown", session.function("close", map[string]any{"tab": "t9"}, true), "there is no tab t9")
	has(t, "close", session.function("close", map[string]any{"tab": "t1"}, false), "closed t1")
	has(t, "no tab", session.code(`return bf.snapshot()`, true), "no tab is open")
	has(t, "close again", session.function("close", map[string]any{"tab": "t1"}, true), "there is no tab t1")
}

// A window a click opens (a pop-up, or a link to a new window) is the session's next tab: the click's
// result names it, the session reads it, and finish closes it. Run with BF_CDP_TEST=1.
func TestOpenedWindowsInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t, "session")
	session.function("open", map[string]any{"url": site + "/opens"}, false)
	snap := session.code(`return bf.snapshot()`, false)

	has(t, "pop-up", session.function("click", map[string]any{"ref": refOf(t, snap, "button: Pop up")}, false), "t1 opened a window: t2")
	has(t, "link", session.function("click", map[string]any{"ref": refOf(t, snap, "New window"), "tab": "t1"}, false), "t1 opened a window: t3")
	has(t, "read", session.code(`return bf.snapshot({tab: "t2"})`, false), "Second page")
	has(t, "tabs", session.code(`return bf.tabs()`, false), "t2,", "t3,")

	popUp, _ := session.server.TargetID("t2")
	session.function("finish", map[string]any{}, false)

	if !gone(t, session.server.browserConfig().Port, popUp) {
		t.Error("finish left the pop-up open")
	}
}

// Controls in a frame from the same site take clicks, typing and a pick from a dropdown, in a frame
// further down the page with a border and padding, and in a frame that scrolls on its own. Run with
// BF_CDP_TEST=1.
func TestFrameFormInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/form":
			fmt.Fprint(w, `<!doctype html><label>Name <input id=who></label> <label>Size <select id=size><option>Small</option><option>Large</option></select></label>
<button onclick="parent.document.title = who.value + '/' + size.value">Send</button>`)
		case "/long":
			fmt.Fprint(w, `<!doctype html><p>Top of the list</p><div style="height: 1500px"></div><button onclick="parent.document.title += '/far'">Far down</button>`)
		default:
			fmt.Fprint(w, `<!doctype html><title>Frames</title><div style="height: 1200px"></div>
<iframe src="/form" style="margin-left: 150px; width: 500px; height: 120px; border: 6px solid; padding: 10px"></iframe>
<iframe src="/long" style="width: 400px; height: 200px"></iframe><div style="height: 600px"></div>`)
		}
	}))
	defer site.Close()

	session.function("open", map[string]any{"url": site.URL}, false)
	snap := session.code(`return bf.snapshot({full: true})`, false)

	session.function("type", map[string]any{"ref": refOf(t, snap, "textbox: Name"), "text": "Ann"}, false)
	session.function("select", map[string]any{"ref": refOf(t, snap, "combobox: Size"), "option": "Large"}, false)
	has(t, "send", session.function("click", map[string]any{"ref": refOf(t, snap, "button: Send")}, false), `"title":"Ann/Large"`)
	has(t, "far down", session.function("click", map[string]any{"ref": refOf(t, snap, "button: Far down")}, false), `"title":"Ann/Large/far"`)
}

// A page that never stops changing (an animation, a live counter) still lets open and click return, at
// the settle cap, with a note that the page was still changing.
func TestChangingPageInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Ticker</title><p id=count>0</p><button onclick="document.title = 'Clicked'">Go</button>
<script>setInterval(() => count.textContent = +count.textContent + 1, 20)</script>`)
	}))
	defer site.Close()

	began := time.Now()
	opened := session.function("open", map[string]any{"url": site.URL}, false)
	snap := session.code(`return bf.snapshot()`, false)
	clicked := session.function("click", map[string]any{"ref": refOf(t, snap, "button: Go")}, false)

	has(t, "open", opened, "still changing")
	has(t, "click", clicked, "still changing", `"title":"Clicked"`)

	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("open and click took %s", took)
	}
}

// A browser the session started closes once no page is open in it and no call has come for
// unusedGrace; the next call starts it again. One with a tab handed to the person stays.
func TestUnusedBrowserInChrome(t *testing.T) {
	t.Parallel()

	later := func(by time.Duration) time.Time { return time.Now().Add(by) }

	t.Run("no page left", func(t *testing.T) {
		t.Parallel()

		session, site := start(t)
		session.function("open", map[string]any{"url": site}, false)
		session.function("close", map[string]any{"tab": "t1"}, false)

		session.server.closeUnused(t.Context(), time.Now())

		if browser.WebSocketURL(session.server.browserConfig()) == "" {
			t.Fatal("the browser closed before unusedGrace passed")
		}

		session.server.closeUnused(t.Context(), later(unusedGrace+time.Second))

		if browser.WebSocketURL(session.server.browserConfig()) != "" {
			t.Fatal("the browser with no page open is still running")
		}

		has(t, "again", session.function("open", map[string]any{"url": site + "/next"}, false), `"tab":"t2"`)
	})

	t.Run("handed to the person", func(t *testing.T) {
		t.Parallel()

		session, site := start(t)
		session.function("open", map[string]any{"url": site}, false)

		if err := session.server.Release("t1"); err != nil {
			t.Fatal(err)
		}

		session.server.closeUnused(t.Context(), later(unusedGrace+time.Second))

		if browser.WebSocketURL(session.server.browserConfig()) == "" {
			t.Error("the browser ended with a tab open for the person")
		}
	})

	// A browser left by a process that ended without closing it is closed by the next session on the
	// home, once it has found it unused at every look for unusedGrace.
	t.Run("left by an ended process", func(t *testing.T) {
		t.Parallel()

		session, site := start(t)
		session.function("open", map[string]any{"url": site}, false)
		session.function("close", map[string]any{"tab": "t1"}, false)

		next := newServer(t, session.server.options.Home)
		t.Cleanup(next.Close)

		next.closeUnused(t.Context(), later(unusedGrace+time.Second))

		if browser.WebSocketURL(next.browserConfig()) == "" {
			t.Fatal("closed at the first look")
		}

		next.closeUnused(t.Context(), later(2*unusedGrace+time.Second))

		if browser.WebSocketURL(next.browserConfig()) != "" {
			t.Error("the browser left running is still open")
		}
	})
}
