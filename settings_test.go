package browserfriend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/humanize"
)

func TestDefaults(t *testing.T) {
	settings := defaults()
	if err := settings.check(); err != nil {
		t.Fatalf("the defaults do not pass their own check: %v", err)
	}

	if settings.Browser.Port != 9230 || settings.Browser.Kind != "chrome" || settings.Guard != "cut" || settings.Captchas != "checkbox" || settings.Timing != cdp.DefaultTiming ||
		settings.SiteGap != (humanize.Range{}) || settings.CaptchaGap != (humanize.Range{30000, 90000}) ||
		settings.Program.TimeMs != 120000 || settings.Program.Calls != 100 || settings.Program.Result != 100000 || settings.Program.Parallel != 4 {
		t.Errorf("defaults: %+v", settings)
	}
}

// The file changes the defaults and the session changes the file's: each names only what changes.
func TestLayers(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"guard": "stop", "timing": {"pace": 0.5}, "browser": {"kind": "edge"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	file, err := load(home)
	if err != nil {
		t.Fatal(err)
	}

	settings, err := file.patch([]byte(`{"timing": {"key_hold_ms": [10, 20]}, "site_gap_ms": [1000, 2000], "browser": {"port": 9500}}`))
	if err != nil {
		t.Fatal(err)
	}

	want := defaults()
	want.Guard, want.Timing.Pace, want.Browser.Kind = "stop", 0.5, "edge"

	want.Timing.KeyHold, want.SiteGap, want.Browser.Port = humanize.Range{10, 20}, humanize.Range{1000, 2000}, 9500
	if !reflect.DeepEqual(settings, want) {
		t.Errorf("layered:\n got %+v\nwant %+v", settings, want)
	}

	if file.SiteGap != (humanize.Range{}) || file.Browser.Port != 9230 {
		t.Errorf("patch changed the settings it was applied to: %+v", file)
	}
}

// Every value check refuses says which and why, and the settings it was applied to are kept.
func TestCheck(t *testing.T) {
	bad := map[string]string{
		`{"site_gap_ms": [-1, 5]}`:                           "site_gap_ms must be [low, high] with 0 <= low <= high",
		`{"captcha_gap_ms": [5, 1]}`:                         "captcha_gap_ms must be",
		`{"timing": {"move_step_ms": [2, 1]}}`:               "move_step_ms must be",
		`{"timing": {"hover_ms": [2, 1]}}`:                   "hover_ms must be",
		`{"timing": {"click_hold_ms": [2, 1]}}`:              "click_hold_ms must be",
		`{"timing": {"wheel_step_ms": [2, 1]}}`:              "wheel_step_ms must be",
		`{"timing": {"key_pause_ms": [2, 1]}}`:               "key_pause_ms must be",
		`{"timing": {"key_hold_ms": [2, 1]}}`:                "key_hold_ms must be",
		`{"timing": {"look_ms": [5000, 1500]}}`:              "look_ms must be",
		`{"timing": {"skim_ms": [0, 2000]}}`:                 "skim_ms starts at 0, which always gives 0",
		`{"timing": {"typing": {"interval_ms": [2, 1]}}}`:    "typing.interval_ms must be",
		`{"timing": {"typing": {"hold_bounds_ms": [2, 1]}}}`: "typing.hold_bounds_ms must be",
		`{"timing": {"typing": {"wpm": [90, 40]}}}`:          "typing.wpm must be",
		`{"timing": {"typing": {"wpm": [0, 0]}}}`:            "typing.wpm must be above 0",
		`{"timing": {"typing": {"wpm": [0, 40]}}}`:           "typing.wpm starts at 0, which always gives 0",
		`{"site_gap_ms": [0, 5000]}`:                         "site_gap_ms starts at 0, which always gives 0",
		`{"timing": {"input_ack_ms": 0}}`:                    "timing.input_ack_ms must be above 0",
		`{"browser": {"kind": "netscape"}}`:                  "browser.kind is one of chrome, edge, brave, chromium",
		`{"site_gap": [2000, 6000]}`:                         `settings: json: unknown field "site_gap"`,
		`{"timing": {"pase": 0.5}}`:                          `unknown field "pase"`,
		`{"guard": "cut"} {"guard": "off"}`:                  "settings: more than one JSON value",
		`{"timing": {"pace": -0.1}}`:                         "timing.pace must be 0 or more",
		`{"guard": "maybe"}`:                                 `guard is "cut", "stop" or "off"`,
		`{"passwords": "sometimes"}`:                         `passwords is "allow", "saved" or "refuse"`,
		`{"captchas": "solve"}`:                              `captchas is "person" or "checkbox"`,
		`{"sites": {"allow": ["https://bank.com"]}}`:         "list sites by name",
		`{"sites": {"confirm": ["Bank.com"]}}`:               "list sites by name",
		`{"sites": {"confirm": ["bank.com/pay"]}}`:           "list sites by name",
		`{"sites": {"ask": "always"}}`:                       `sites.ask is "session" or "each"`,
		`{"uploads": "some"}`:                                `uploads is "any", "folders" or "refuse"`,
		`{"uploads": "folders"}`:                             "needs upload_folders",
		`{"upload_folders": ["cv"]}`:                         "full paths, or start with ~/",
		`{"downloads": "ask"}`:                               `downloads is "refuse" or "allow"`,
		`{"tabs": {"open": "pane"}}`:                         `tabs.open is "window" or "tab"`,
		`{"tabs": {"max": 0}}`:                               "tabs.max must be 1 or more",
		`{"tabs": {"idle_minutes": -1}}`:                     "tabs.idle_minutes 0 (never) or more",
		`{"browser": {"port": 0}}`:                           "browser.port must be 1 to 65535",
		`{"browser": {"port": 65536}}`:                       "browser.port must be 1 to 65535",
		`{"program": {"time_ms": 0}}`:                        "program limits must be above 0",
		`{"program": {"calls": 0}}`:                          "program limits must be above 0",
		`{"program": {"result": -1}}`:                        "program limits must be above 0",
		`{"program": {"parallel": 0}}`:                       "program limits must be above 0",
		`{"guard": 1}`:                                       "settings: json: cannot unmarshal",
		`{"guard": `:                                         "settings: unexpected EOF",
	}
	for change, want := range bad {
		if _, err := defaults().patch([]byte(change)); err == nil || !strings.HasPrefix(err.Error(), "settings: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", change, err, want)
		}
	}
}

// No settings file is the defaults; a file that is not settings, or cannot be read, fails.
func TestLoad(t *testing.T) {
	home := t.TempDir()
	if settings, err := load(home); err != nil || !reflect.DeepEqual(settings, defaults()) {
		t.Errorf("no file: %+v %v", settings, err)
	}

	file := filepath.Join(home, "settings.json")
	os.WriteFile(file, []byte(`{"guard": "stop"`), 0o600)

	if _, err := load(home); err == nil || !strings.HasPrefix(err.Error(), "settings: ") {
		t.Errorf("broken file: %v", err)
	}

	os.WriteFile(file, []byte(`{"browser": {"port": -1}}`), 0o600)

	if _, err := load(home); err == nil || !strings.Contains(err.Error(), "browser.port") {
		t.Errorf("bad value: %v", err)
	}

	os.Remove(file)
	os.Mkdir(file, 0o700) // there, but not a file

	if _, err := load(home); err == nil {
		t.Error("unreadable file: no error")
	}
}

// savePort writes the port into settings.json, keeping everything else in it, readable by its owner only.
func TestSavePort(t *testing.T) {
	home := t.TempDir()

	file := filepath.Join(home, "settings.json")
	if err := savePort(home, 9301); err != nil {
		t.Fatal(err)
	}

	if data, _ := os.ReadFile(file); string(data) != "{\n  \"browser\": {\n    \"port\": 9301\n  }\n}\n" {
		t.Errorf("new file:\n%s", data)
	}

	os.WriteFile(file, []byte(`{"guard": "stop", "browser": {"kind": "brave", "port": 9301}, "extra": [1]}`), 0o600)

	if err := savePort(home, 9302); err != nil {
		t.Fatal(err)
	}

	var fields map[string]any

	data, _ := os.ReadFile(file)
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}

	browserFields := fields["browser"].(map[string]any)
	if fields["guard"] != "stop" || browserFields["kind"] != "brave" || browserFields["port"] != 9302.0 || fields["extra"] == nil {
		t.Errorf("kept file:\n%s", data)
	}

	if info, err := os.Stat(file); runtime.GOOS != "windows" && (err != nil || info.Mode().Perm() != 0o600) {
		t.Errorf("permissions: %v %v", info.Mode(), err)
	}

	os.WriteFile(file, []byte(`not json`), 0o600)

	if err := savePort(home, 9303); err == nil {
		t.Error("a broken file was overwritten")
	}

	if data, _ := os.ReadFile(file); string(data) != "not json" {
		t.Errorf("a broken file changed: %s", data)
	}
}

// The settings function reads the settings, changes part of them for the session, and refuses a bad
// change without changing anything.
func TestSettingsFunction(t *testing.T) {
	server := newServer(t, t.TempDir())

	ctx := t.Context()
	if got, err := server.settings(ctx, json.RawMessage("{}")); err != nil || !reflect.DeepEqual(got, defaults()) {
		t.Errorf("settings({}): %+v %v", got, err)
	}

	got, err := server.settings(ctx, json.RawMessage(`{"guard": "off"}`))
	if err != nil || got.(Settings).Guard != "off" || server.sessionSettings.Guard != "off" {
		t.Errorf("change: %+v %v", got, err)
	}

	if _, err := server.settings(ctx, json.RawMessage(`{"guard": "maybe", "timing": {"pace": 2}}`)); err == nil || !strings.Contains(err.Error(), "guard is") {
		t.Errorf("bad change: %v", err)
	}

	if _, err := server.settings(ctx, json.RawMessage(`{"features": {"session": true}}`)); err == nil || !strings.Contains(err.Error(), "next session") {
		t.Errorf("features changed for the session: %v", err)
	}

	if _, err := server.settings(ctx, json.RawMessage(`{"passwords": "refuse"}`)); err == nil || !strings.Contains(err.Error(), "passwords is set only in settings.json") {
		t.Errorf("passwords changed for the session: %v", err)
	}

	if _, err := server.settings(ctx, json.RawMessage(`{"captchas": "person"}`)); err == nil || !strings.Contains(err.Error(), "captchas is set only in settings.json") {
		t.Errorf("captchas changed for the session: %v", err)
	}

	for _, change := range []string{`{"sites": {"allow": ["shop.com"]}}`, `{"sites": {"confirm": ["bank.com"]}}`, `{"sites": {"ask": "each"}}`} {
		if _, err := server.settings(ctx, json.RawMessage(change)); err == nil || !strings.Contains(err.Error(), "sites is set only in settings.json") {
			t.Errorf("%s changed for the session: %v", change, err)
		}
	}

	for _, change := range []string{`{"uploads": "refuse"}`, `{"upload_folders": ["~/cv"]}`, `{"downloads": "allow"}`, `{"screenshots": "show"}`} {
		if _, err := server.settings(ctx, json.RawMessage(change)); err == nil || !strings.Contains(err.Error(), "only in settings.json") {
			t.Errorf("%s changed for the session: %v", change, err)
		}
	}

	if _, err := server.settings(ctx, json.RawMessage(`{"tabs": {"open": "tab"}}`)); err != nil {
		t.Errorf("tabs.open is the agent's to change too: %v", err)
	}

	for _, change := range []string{`{"program": {"calls": 5}}`, `{"browser": {"kind": "edge"}}`} {
		if _, err := server.settings(ctx, json.RawMessage(change)); err == nil || !strings.Contains(err.Error(), "set them in settings.json") {
			t.Errorf("%s changed for the session: %v", change, err)
		}
	}

	if server.sessionSettings.Guard != "off" || server.sessionSettings.Timing.Pace != defaults().Timing.Pace || server.sessionSettings.Features.Session ||
		server.sessionSettings.Program.Calls != defaults().Program.Calls || server.sessionSettings.Browser.Kind != "chrome" {
		t.Errorf("a refused change changed the settings: %+v", server.sessionSettings)
	}
}

// Through the tool on a running browser: a change applies to the session at once (guard stop stops
// the next read).
func TestSettingsInChrome(t *testing.T) {
	t.Parallel()
	session, site := start(t)
	session.function("open", map[string]any{"url": site}, false)
	has(t, "settings", session.function("settings", map[string]any{"timing": map[string]any{"pace": 0.5}}, false), `"pace":0.5`)
	has(t, "bad settings", session.function("settings", map[string]any{"guard": "maybe"}, true), "guard is")
	session.function("settings", map[string]any{"guard": "stop", "timing": map[string]any{"pace": 0}}, false)
	has(t, "guard stop", session.code(`return bf.snapshot({full: true})`, true), "stopped")
	session.function("settings", map[string]any{"guard": "cut"}, false)
	has(t, "guard cut", session.code(`return bf.snapshot({full: true})`, false), "removed text aimed at AI agents")

	// The title is page text too: cut, or stopped, wherever it comes back.
	told := session.function("open", map[string]any{"url": site + "/told"}, false)
	has(t, "title cut", told, "removed: possible prompt injection", "removed text aimed at AI agents")

	if strings.Contains(told, "system prompt") {
		t.Errorf("an injected title reached the agent:\n%s", told)
	}

	session.function("settings", map[string]any{"guard": "stop"}, false)
	has(t, "title stopped", session.function("wait", map[string]any{}, true), "stopped")
}

// With passwords refused, type will not type into a field that takes a password (a password input, or
// one that asks for a current or new password) and leaves it empty; other fields take text. Run with
// BF_CDP_TEST=1.
func TestPasswordsRefusedInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)
	session.server.mutex.Lock()
	session.server.sessionSettings.Passwords = "refuse"
	session.server.mutex.Unlock()

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Sign in</title><label>Email <input id=email></label>
<label>Password <input id=secret type=password></label><label>Code <input id=code autocomplete="one-time-code"></label>
<label>Passphrase <input id=phrase autocomplete="username current-password"></label>`)
	}))
	defer site.Close()

	session.function("open", map[string]any{"url": site.URL}, false)
	snap := session.code(`return bf.snapshot()`, false)

	for _, label := range []string{"textbox: Password", "textbox: Passphrase"} {
		has(t, label, session.function("type", map[string]any{"ref": refOf(t, snap, label), "text": "hunter2"}, true), "takes a password", "ask the person")
	}

	session.function("type", map[string]any{"ref": refOf(t, snap, "textbox: Email"), "text": "a@b.c"}, false)
	session.function("type", map[string]any{"ref": refOf(t, snap, "textbox: Code"), "text": "123456"}, false)
	has(t, "values", session.code(`return bf.query({js: "return [email.value, secret.value, code.value, phrase.value].join('|')"})`, false), "a@b.c||123456|")
}
