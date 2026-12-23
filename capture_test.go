package browserfriend

import (
	"encoding/json"
	"fmt"
	"image/gif"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The page counts what it can notice of a capture: a resize, a scroll, losing the focus or the view.
const watched = `<!doctype html><title>Watched</title><body style="margin:0"><h1 id=h>Top</h1><div style="height:3000px;background:linear-gradient(red,blue)"></div>
<script>const note = event => { document.body.dataset.noticed = (document.body.dataset.noticed || '') + event.type + ' ' };
for (const type of ["resize", "scroll", "blur", "focus"]) addEventListener(type, note);
document.addEventListener("visibilitychange", note); visualViewport.addEventListener("resize", note);
new ResizeObserver(entries => { if (window.once) note({type: "observed"}); window.once = true }).observe(document.documentElement);
matchMedia("(min-height: 1500px)").addEventListener("change", note)</script>`

func serve(t *testing.T, html string) string {
	t.Helper()

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, html) }))
	t.Cleanup(site.Close)

	return site.URL
}

// watch opens the watched page. Its new window takes its size a moment after the page loads, which is not
// a capture's doing, so it waits that out and forgets it.
func (s *session) watch() {
	s.t.Helper()
	s.function("open", map[string]any{"url": serve(s.t, watched)}, false)
	s.function("wait", map[string]any{"ms": 1000}, false)
	s.t.Logf("before any capture the page noticed %q", s.noticed())
}

// noticed is what the watched page noticed since the last call.
func (s *session) noticed() string {
	s.t.Helper()

	return s.function("query", map[string]any{"js": "const seen = document.body.dataset.noticed || ''; document.body.dataset.noticed = ''; return seen"}, false)
}

// taken is what screenshot and record return.
type taken struct {
	Tab, File     string
	Width, Height int
	Seconds       float64
}

func (s *session) capture(name string, args map[string]any) taken {
	s.t.Helper()

	var out taken

	text, _, _ := strings.Cut(s.function(name, args, false), `{"events"`)
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		s.t.Fatalf("%s: %v", text, err)
	}

	return out
}

// show sets screenshots to "show", as settings.json would.
func (s *session) show() {
	s.server.mutex.Lock()
	s.server.sessionSettings.Screenshots = "show"
	s.server.mutex.Unlock()
}

// images runs a program and counts the pictures in its result.
func (s *session) images(code string) (int, string) {
	s.t.Helper()

	result, err := s.client.CallTool(s.t.Context(), &mcp.CallToolParams{Name: "bf", Arguments: map[string]any{"code": code}})
	if err != nil {
		s.t.Fatal(err)
	}

	count, text := 0, ""

	for _, content := range result.Content {
		switch content := content.(type) {
		case *mcp.ImageContent:
			if content.MIMEType != "image/jpeg" || len(content.Data) == 0 {
				s.t.Errorf("a picture of %d bytes, %s", len(content.Data), content.MIMEType)
			}

			count++
		case *mcp.TextContent:
			text += content.Text
		}
	}

	return count, text
}

// screenshot saves what is in view as a new file each time, and the page does not notice.
func TestScreenshotInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t, "capture")
	session.watch()

	first, second := session.capture("screenshot", nil), session.capture("screenshot", nil)
	if first.File == second.File {
		t.Errorf("both in %s", first.File)
	}

	for _, shot := range []taken{first, second} {
		file, err := os.Open(shot.File)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()

		if size, err := png.DecodeConfig(file); err != nil || size.Width != shot.Width || size.Height != shot.Height {
			t.Errorf("%s: %+v %v", shot.File, size, err)
		}

		if filepath.Dir(shot.File) != filepath.Join(session.server.options.Home, "captures") {
			t.Errorf("saved to %s", shot.File)
		}
	}

	if noticed := session.noticed(); noticed != "" {
		t.Errorf("the page noticed %s", noticed)
	}
}

// The agent sees a picture only when the settings allow it, and never one of a page with text the guard
// cuts; a page that shows a saved password is not pictured at all.
func TestShowInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t, "capture")
	session.function("open", map[string]any{"url": site + "/next"}, false)
	has(t, "not allowed", session.function("screenshot", map[string]any{"show": true}, true), "for the person only", "settings.json")
	session.show()

	if count, text := session.images(`return bf.screenshot({show: true}).file`); count != 1 || !strings.HasSuffix(text, ".png") {
		t.Errorf("%d pictures: %s", count, text)
	}

	if count, text := session.images(`return bf.screenshot().file`); count != 0 {
		t.Errorf("%d pictures not asked for: %s", count, text)
	}

	if count, text := session.images(`for (let i = 0; i < 5; i++) bf.screenshot({show: true})`); count != shownMost {
		t.Errorf("%d pictures: %s", count, text)
	} else {
		has(t, "too many", text, "at most 4")
	}

	count, text := session.images(`bf.open({url: "` + site + `"}); return bf.screenshot({show: true}).file`)
	if count != 0 {
		t.Error("the agent saw a page with text aimed at it")
	}

	has(t, "aimed at agents", text, ".png", "not shown to you")

	session.server.mutex.Lock()
	session.server.secrets = []string{"swordfish9"}
	session.server.mutex.Unlock()

	session.function("open", map[string]any{"url": serve(t, `<!doctype html><label>Password <input value=swordfish9></label>`)}, false)
	has(t, "a saved password", session.function("screenshot", nil, true), "shows a saved password")
}

// record goes on across programs and pages, another site's included, and saves a GIF, which the page does
// not notice. A tab that closes has its recording saved first.
func TestRecordInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t, "capture")
	has(t, "none", session.function("record", map[string]any{"stop": true}, true), "not being recorded")

	session.watch()
	session.function("record", nil, false)
	has(t, "twice", session.function("record", nil, true), "already")
	session.function("wait", map[string]any{"ms": 400}, false)
	session.function("screenshot", nil, false)

	if noticed := session.noticed(); noticed != "" {
		t.Errorf("the page noticed %s", noticed)
	}

	session.function("open", map[string]any{"url": strings.Replace(site, "127.0.0.1", "localhost", 1) + "/next", "tab": "t1"}, false)
	session.function("wait", map[string]any{"ms": 400}, false)

	saved := session.capture("record", map[string]any{"stop": true})

	file, err := os.Open(saved.File)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	recording, err := gif.DecodeAll(file)
	if err != nil {
		t.Fatal(err)
	}

	if len(recording.Image) < 2 || max(recording.Config.Width, recording.Config.Height) > recordSide || saved.Seconds <= 0 {
		t.Errorf("%+v: %d pictures of %dx%d", saved, len(recording.Image), recording.Config.Width, recording.Config.Height)
	}

	// The second site's page is nearly all white where the first had its gradient.
	last := recording.Image[len(recording.Image)-1]
	if r, g, b, _ := last.At(recording.Config.Width/2, recording.Config.Height/2).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Errorf("the recording ends on %d %d %d, want the second page's white", r>>8, g>>8, b>>8)
	}

	session.function("record", nil, false)
	session.function("wait", map[string]any{"ms": 300}, false)
	has(t, "closed", session.function("close", map[string]any{"tab": "t1"}, false), "saved its recording to", ".gif")
}

// A name given is the file's, numbered when it is taken; record takes it at either end. captures then
// finds them.
func TestCaptureNamesInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t, "capture")
	session.function("open", map[string]any{"url": site + "/next"}, false)

	named := map[string]any{"name": "checkout"}
	for _, want := range []string{"checkout.png", "checkout (2).png"} {
		if got := filepath.Base(session.capture("screenshot", named).File); got != want {
			t.Errorf("saved %s, want %s", got, want)
		}
	}

	for _, names := range [][3]string{{"begun", "", "begun.gif"}, {"begun", "ended.gif", "ended.gif"}} {
		session.function("record", map[string]any{"name": names[0]}, false)
		session.function("wait", map[string]any{"ms": 300}, false)

		if got := filepath.Base(session.capture("record", map[string]any{"stop": true, "name": names[1]}).File); got != names[2] {
			t.Errorf("saved %s, want %s", got, names[2])
		}
	}

	has(t, "found", session.code(`return bf.captures({name: "CHECK"}).files.map(f => f.name).sort().join()`, false), "checkout (2).png,checkout.png")
	has(t, "deleted", session.code(`return bf.captures({name: "checkout", delete: true}).deleted.length + " " + bf.captures().files.length`, false), "2 2")
}

func TestCaptureName(t *testing.T) {
	t.Parallel()

	for given, want := range map[string]string{
		"": "", "checkout-error": "checkout-error", "Step 1.PNG": "Step 1", "v1.2": "v1.2", "Übersicht": "Übersicht",
		"../../.ssh/key": "ssh-key", `C:\a`: "C-a", "a\nb": "a-b", strings.Repeat("x", 90): strings.Repeat("x", 60),
	} {
		if got, err := captureName(given); got != want || err != nil {
			t.Errorf("%q became %q %v, want %q", given, got, err, want)
		}
	}

	for _, given := range []string{"..", "/", ".png", "???"} {
		if got, err := captureName(given); err == nil {
			t.Errorf("%q became %q, want an error", given, got)
		}
	}
}

// captures lists the newest first, narrowed by name and age, and deletes only what it was told to: never
// without a filter, nor another kind of file, a folder, a link or what a link leads to.
func TestCaptures(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	server, folder, outside := newServer(t, home), filepath.Join(home, "captures"), filepath.Join(home, "outside.png")

	run := func(arguments string) string {
		t.Helper()

		var in args
		if err := json.Unmarshal([]byte(arguments), &in); err != nil {
			t.Fatal(err)
		}

		out, err := server.captures(t.Context(), in)
		if err != nil {
			return err.Error()
		}

		names := []string{}

		listed := out.(map[string]any)
		if deleted, ok := listed["deleted"].([]string); ok {
			names = deleted
		} else {
			for _, file := range listed["files"].([]saved) {
				names = append(names, file.Name)
			}
		}

		return strings.Join(names, ",")
	}

	if got := run(`{}`); got != "" {
		t.Errorf("with no folder yet: %s", got)
	}

	if err := os.MkdirAll(filepath.Join(folder, "folder.png"), 0o700); err != nil {
		t.Fatal(err)
	}

	for name, days := range map[string]int{"new.png": 0, "week.gif": 7, "month.png": 30, "notes.txt": 30, "../outside.png": 30} {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		made := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		if err := os.Chtimes(path, made, made); err != nil {
			t.Fatal(err)
		}
	}

	os.Symlink(outside, filepath.Join(folder, "link.png")) // not every Windows account may

	for _, test := range [][2]string{
		{`{}`, "new.png,week.gif,month.png"},
		{`{"days": 5}`, "week.gif,month.png"},
		{`{"name": "WEEK"}`, "week.gif"},
		{`{"delete": true}`, "captures: say which to delete with name or days; days: 0 deletes all"},
		{`{"delete": true, "name": "../outside"}`, ""},
		{`{"delete": true, "days": 20}`, "month.png"},
		{`{}`, "new.png,week.gif"},
		{`{"delete": true, "days": 0}`, "new.png,week.gif"},
		{`{}`, ""},
	} {
		if got := run(test[0]); got != test[1] {
			t.Errorf("%s: %q, want %q", test[0], got, test[1])
		}
	}

	for _, path := range []string{outside, filepath.Join(folder, "notes.txt"), filepath.Join(folder, "folder.png")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s is gone: %v", path, err)
		}
	}
}

// A frame soon after another takes its place, so the last is always kept; at a limit the rest is left out.
func TestRecordingAdd(t *testing.T) {
	t.Parallel()

	begun := time.Now()
	r := &recording{started: begun}

	r.add([]byte("a"), begun)
	r.add([]byte("bcd"), begun.Add(recordEvery/2))

	if len(r.frames) != 1 || string(r.frames[0].PNG) != "bcd" || r.bytes != 3 {
		t.Errorf("%d frames, %d bytes", len(r.frames), r.bytes)
	}

	for i := range recordFrames + 5 {
		r.add([]byte("e"), begun.Add(time.Duration(i+1)*recordEvery))
	}

	if len(r.frames) != recordFrames || !r.full {
		t.Errorf("%d frames, full %v", len(r.frames), r.full)
	}

	late := &recording{started: begun}
	late.add([]byte("a"), begun.Add(recordTime+time.Second))

	if len(late.frames) != 0 || !late.full {
		t.Error("a frame past the time limit was kept")
	}
}

// A recording is scaled down to recordSide, and a sharp one keeps more of a large window.
func TestRecordSharpInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t, "capture")
	session.function("open", map[string]any{"url": site + "/next"}, false)

	tab, _, err := session.server.tab(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}

	large := map[string]any{"width": 2400, "height": 1200, "deviceScaleFactor": 1, "mobile": false}
	if err := tab.Call(t.Context(), "Emulation.setDeviceMetricsOverride", large, nil); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		sharp bool
		width int
	}{{false, recordSide}, {true, 2400}} {
		session.function("record", map[string]any{"sharp": test.sharp}, false)
		session.function("wait", map[string]any{"ms": 500}, false)

		file, err := os.Open(session.capture("record", map[string]any{"stop": true}).File)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()

		if size, err := gif.DecodeConfig(file); err != nil || size.Width != test.width {
			t.Errorf("sharp %v: %d wide, want %d (%v)", test.sharp, size.Width, test.width, err)
		}
	}
}
