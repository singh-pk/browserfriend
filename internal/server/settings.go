package server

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

// Settings are everything a person or an agent can change. Defaults holds them all; the settings file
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
}

// Defaults: a person's pace, no wait between pages on a site until it shows a captcha.
func Defaults() Settings {
	var s Settings
	s.Browser.Port = 9230
	s.Browser.Kind = "chrome"
	s.Timing = cdp.DefaultTiming
	s.CaptchaGap = humanize.Range{30000, 90000}
	s.Guard = "cut"
	s.Program.TimeMs, s.Program.Calls, s.Program.Result, s.Program.Parallel = 120000, 100, 100000, 4
	return s
}

// patch applies the JSON object p, which names only what changes, to a copy of s.
func (s Settings) patch(p []byte) (Settings, error) {
	if err := json.Unmarshal(p, &s); err != nil {
		return s, fmt.Errorf("settings: %w", err)
	}
	return s, s.check()
}

func (s Settings) check() error {
	t := s.Timing
	for name, r := range map[string]humanize.Range{
		"site_gap_ms": s.SiteGap, "captcha_gap_ms": s.CaptchaGap,
		"move_step_ms": t.MoveStep, "hover_ms": t.Hover, "click_hold_ms": t.ClickHold,
		"wheel_step_ms": t.WheelStep, "key_pause_ms": t.KeyPause, "key_hold_ms": t.KeyHold,
		"typing.interval_ms": t.Typing.Interval, "typing.hold_bounds_ms": t.Typing.Hold, "typing.wpm": t.Typing.WPM,
	} {
		if r[0] < 0 || r[1] < r[0] {
			return fmt.Errorf("settings: %s must be [low, high] with 0 <= low <= high", name)
		}
	}
	switch {
	case t.Pace < 0:
		return errors.New("settings: timing.pace must be 0 or more")
	case t.Typing.WPM[0] <= 0:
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

// load is Defaults with the settings file over them; no file is no change.
func load(home string) (Settings, error) {
	b, err := os.ReadFile(filepath.Join(home, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	return Defaults().patch(b)
}

// savePort keeps the browser's new port in the settings file, changing nothing else in it.
func savePort(home string, port int) error {
	file := filepath.Join(home, "settings.json")
	m := map[string]any{}
	if b, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
	}
	br, _ := m["browser"].(map[string]any)
	if br == nil {
		br = map[string]any{}
	}
	br["port"] = port
	m["browser"] = br
	b, _ := json.MarshalIndent(m, "", "  ")
	return safefile.Write(file, append(b, '\n'), 0o600)
}

// addSettings adds the function that reads the settings and changes them for the session.
func (s *Server) addSettings(sf *mcptool.Tool) {
	mcptool.Add(sf, mcptool.Func{
		Name: "settings", Summary: "read or change the settings",
		Description: "Returns the settings; given a part of them, changes that part for this session first (e.g. {timing: {pace: 0.5}}, " +
			"{guard: \"stop\"}, {site_gap_ms: [2000, 6000]}). Durations are milliseconds, [low, high] ranges are drawn at random. " +
			"Program limits and the browser take effect on the next start.",
		Schema: mcptool.Object{"type": "object", "additionalProperties": true},
	}, s.settings)
}

func (s *Server) settings(_ context.Context, in json.RawMessage) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(in) > 0 && string(in) != "null" && string(in) != "{}" {
		set, err := s.set.patch(in)
		if err != nil {
			return nil, mcptool.Shown(err.Error())
		}
		s.set = set
		if s.b != nil {
			s.b.SetTiming(set.Timing)
		}
	}
	return s.set, nil
}
