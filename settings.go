package browserfriend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/humanize"
	"github.com/singh-pk/browserfriend/internal/safefile"
	"github.com/singh-pk/browserfriend/mcptool"
)

// Settings are everything a person or an agent can change. defaults holds them all; the settings file
// in the home folder, then the settings action, change any part.
type Settings struct {
	Browser struct {
		Port       int    `json:"port"`       // the local debugging port of the server's own browser
		Kind       string `json:"kind"`       // chrome, edge, brave or chromium
		Executable string `json:"executable"` // a browser program to run instead
	} `json:"browser"`
	Timing     cdp.Timing     `json:"timing"`
	SiteGap    humanize.Range `json:"site_gap_ms"`    // between page loads on one site
	CaptchaGap humanize.Range `json:"captcha_gap_ms"` // instead, once the site has shown a captcha
	Guard      string         `json:"guard"`          // text aimed at AI agents: cut it, stop, or off
	Program    struct {
		TimeMs   int `json:"time_ms"`  // a whole program, its calls included
		Calls    int `json:"calls"`    // calls one program may make
		Result   int `json:"result"`   // bytes of a program's result
		Parallel int `json:"parallel"` // calls batch runs at once
	} `json:"program"`
	// Features are the parts that are off unless asked for: each adds functions to the description and
	// may cost the browser work. They are read when the session starts.
	Features struct {
		Session bool `json:"session"` // park and finish: hand tabs to the person, end the session's work
		Network bool `json:"network"` // requests and body: every tab records its network requests
		Console bool `json:"console"` // console: the browser keeps a log of what pages print
	} `json:"features"`
}

// defaults: a person's pace, no wait between pages on a site until it shows a captcha.
func defaults() Settings {
	var settings Settings

	settings.Browser.Port = 9230
	settings.Browser.Kind = "chrome"
	settings.Timing = cdp.DefaultTiming
	settings.CaptchaGap = humanize.Range{30000, 90000}
	settings.Guard = "cut"
	settings.Program.TimeMs, settings.Program.Calls, settings.Program.Result, settings.Program.Parallel = 120000, 100, 100000, 4

	return settings
}

// patch applies the JSON object change, which names only what changes, to a copy of s.
func (s Settings) patch(change []byte) (Settings, error) {
	if err := json.Unmarshal(change, &s); err != nil {
		return s, fmt.Errorf("settings: %w", err)
	}

	return s, s.check()
}

func (s Settings) check() error {
	timing := s.Timing
	for name, bounds := range map[string]humanize.Range{
		"site_gap_ms": s.SiteGap, "captcha_gap_ms": s.CaptchaGap,
		"move_step_ms": timing.MoveStep, "hover_ms": timing.Hover, "click_hold_ms": timing.ClickHold,
		"wheel_step_ms": timing.WheelStep, "key_pause_ms": timing.KeyPause, "key_hold_ms": timing.KeyHold,
		"typing.interval_ms": timing.Typing.Interval, "typing.hold_bounds_ms": timing.Typing.Hold, "typing.wpm": timing.Typing.WPM,
	} {
		if bounds[0] < 0 || bounds[1] < bounds[0] {
			return fmt.Errorf("settings: %s must be [low, high] with 0 <= low <= high", name)
		}
	}

	switch {
	case timing.Pace < 0:
		return errors.New("settings: timing.pace must be 0 or more")
	case timing.Typing.WPM[0] <= 0:
		return errors.New("settings: typing.wpm must be above 0")
	case s.Guard != "cut" && s.Guard != "stop" && s.Guard != "off":
		return errors.New(`settings: guard is "cut", "stop" or "off"`)
	case s.Browser.Port < 1 || s.Browser.Port > 65535:
		return errors.New("settings: browser.port must be 1 to 65535")
	case s.Program.TimeMs <= 0 || s.Program.Calls <= 0 || s.Program.Result <= 0 || s.Program.Parallel <= 0:
		return errors.New("settings: program limits must be above 0")
	}

	return nil
}

// load is the defaults with the settings file over them; no file is no change.
func load(home string) (Settings, error) {
	data, err := os.ReadFile(filepath.Join(home, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return defaults(), nil
	}

	if err != nil {
		return Settings{}, err
	}

	return defaults().patch(data)
}

// savePort keeps the browser's new port in the settings file, changing nothing else in it.
func savePort(home string, port int) error {
	file := filepath.Join(home, "settings.json")

	fields := map[string]any{}
	if data, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(data, &fields); err != nil {
			return err
		}
	}

	browserFields, _ := fields["browser"].(map[string]any)
	if browserFields == nil {
		browserFields = map[string]any{}
	}

	browserFields["port"] = port
	fields["browser"] = browserFields

	data, _ := json.MarshalIndent(fields, "", "  ")

	return safefile.Write(file, append(data, '\n'), 0o600)
}

// settingsFunctions hold the function that reads the settings and changes them for the session.
func (s *Session) settingsFunctions() []Function {
	return []Function{
		function(false, mcptool.Func{
			Name: "settings", Summary: "read or change the settings",
			Description: "Returns the settings; given a part of them, changes that part for this session first (e.g. {timing: {pace: 0.5}}, " +
				"{guard: \"stop\"}, {site_gap_ms: [2000, 6000]}). Durations are milliseconds, [low, high] ranges are drawn at random. " +
				"Program limits and the browser take effect on the next start, features only from settings.json.",
			Schema: mcptool.Object{"type": "object", "additionalProperties": true},
		}, s.settings),
	}
}

func (s *Session) settings(_ context.Context, change json.RawMessage) (any, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	changed, err := s.sessionSettings.patch(change)
	if err != nil {
		return nil, err
	}

	if changed.Features != s.sessionSettings.Features {
		return nil, errors.New("settings: features take effect in the next session: set them in settings.json")
	}

	s.sessionSettings = changed
	if s.connection != nil {
		s.connection.SetTiming(changed.Timing)
	}

	return changed, nil
}
