package browserfriend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/singh-pk/browserfriend/browser"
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
	Timing        cdp.Timing     `json:"timing"`
	SiteGap       humanize.Range `json:"site_gap_ms"`    // between page loads on one site
	CaptchaGap    humanize.Range `json:"captcha_gap_ms"` // instead, once the site has shown a captcha
	Guard         string         `json:"guard"`          // text aimed at AI agents: cut it, stop, or off
	Passwords     string         `json:"passwords"`      // type into a field that takes a password: allow, saved (only saved sign-ins) or refuse
	Captchas      string         `json:"captchas"`       // person: captchas are the person's; checkbox: the agent sees and clicks their checkboxes
	Uploads       string         `json:"uploads"`        // files upload may put on a page: any, folders (only from upload_folders) or refuse
	UploadFolders []string       `json:"upload_folders"` // the folders uploads may come from, with uploads "folders"
	Downloads     string         `json:"downloads"`      // a file a page sends to save: refuse, or allow into the downloads folder in the home
	Screenshots   string         `json:"screenshots"`    // file: pictures are saved for the person; show: the agent may look at them too
	// Sites keep the agent to the sites the person names. Like passwords, only settings.json sets them.
	Sites struct {
		Allow   []string `json:"allow"`   // the only sites the session's tabs load pages from (a site covers its subdomains); empty: any
		Confirm []string `json:"confirm"` // sites where sending a change (a request other than reading) waits for the person's yes
		Ask     string   `json:"ask"`     // session: a yes holds for the session; each: for the next program only
	} `json:"sites"`
	// ReturnFocus gives the person's focus back when an action brings the browser to the front (macOS).
	ReturnFocus bool `json:"return_focus"`
	Tabs        struct {
		Max         int    `json:"max"`          // the session's own tabs open at once: open closes the one used longest ago
		IdleMinutes int    `json:"idle_minutes"` // a session tab unused this long is closed; 0 never
		Open        string `json:"open"`         // where open puts a new tab: window (one of its own) or tab (in the browser's window)
	} `json:"tabs"`
	Program struct {
		TimeMs   int `json:"time_ms"`  // a whole program, its calls included
		Calls    int `json:"calls"`    // calls one program may make
		Result   int `json:"result"`   // bytes of a program's result
		Parallel int `json:"parallel"` // calls batch runs at once
	} `json:"program"`
	// Features are the parts that can be turned off: each adds functions to the description and may cost
	// the browser work. They are read when the session starts. All but session are on by default.
	Features struct {
		Session bool `json:"session"` // park and finish: hand tabs to the person, end the session's work
		Network bool `json:"network"` // requests and body: every tab records its network requests
		Console bool `json:"console"` // console: the browser keeps a log of what pages print
		Capture bool `json:"capture"` // screenshot and record: pictures of a tab, saved in the home folder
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
	settings.Passwords = "allow"
	settings.Captchas = "checkbox"
	settings.Uploads, settings.Downloads = "any", "refuse"
	settings.Screenshots = "file"
	settings.Sites.Ask = "session"
	settings.Tabs.Open = "window"
	settings.ReturnFocus = true
	settings.Tabs.Max, settings.Tabs.IdleMinutes = 5, 10
	settings.Features.Network, settings.Features.Console, settings.Features.Capture = true, true, true
	settings.Program.TimeMs, settings.Program.Calls, settings.Program.Result, settings.Program.Parallel = 120000, 100, 100000, 4

	return settings
}

// patch applies the JSON object change, which names only what changes, to a copy of s. A key it does
// not know is refused, so a misspelt one is not silently ignored.
func (s Settings) patch(change []byte) (Settings, error) {
	decoder := json.NewDecoder(bytes.NewReader(change))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&s); err != nil {
		return s, fmt.Errorf("settings: %w", err)
	}

	if decoder.More() {
		return s, errors.New("settings: more than one JSON value")
	}

	return s, s.check()
}

func (s Settings) check() error {
	timing := s.Timing
	for name, bounds := range map[string]humanize.Range{
		"site_gap_ms": s.SiteGap, "captcha_gap_ms": s.CaptchaGap,
		"move_step_ms": timing.MoveStep, "hover_ms": timing.Hover, "click_hold_ms": timing.ClickHold,
		"wheel_step_ms": timing.WheelStep, "key_pause_ms": timing.KeyPause, "key_hold_ms": timing.KeyHold,
		"look_ms": timing.Look, "skim_ms": timing.Skim,
		"typing.interval_ms": timing.Typing.Interval, "typing.hold_bounds_ms": timing.Typing.Hold, "typing.wpm": timing.Typing.WPM,
	} {
		if bounds[0] < 0 || bounds[1] < bounds[0] {
			return fmt.Errorf("settings: %s must be [low, high] with 0 <= low <= high", name)
		}

		// A draw stays within half of low and twice high, so a range from 0 always gives 0.
		if bounds[0] == 0 && bounds[1] > 0 {
			return fmt.Errorf("settings: %s starts at 0, which always gives 0: give a low above 0, or [0, 0] for none", name)
		}
	}

	switch {
	case timing.Pace < 0:
		return errors.New("settings: timing.pace must be 0 or more")
	case timing.InputAckMs <= 0:
		return errors.New("settings: timing.input_ack_ms must be above 0")
	case timing.Typing.WPM[0] <= 0:
		return errors.New("settings: typing.wpm must be above 0")
	case s.Guard != "cut" && s.Guard != "stop" && s.Guard != "off":
		return errors.New(`settings: guard is "cut", "stop" or "off"`)
	case s.Passwords != "allow" && s.Passwords != "saved" && s.Passwords != "refuse":
		return errors.New(`settings: passwords is "allow", "saved" or "refuse"`)
	case s.Captchas != "person" && s.Captchas != "checkbox":
		return errors.New(`settings: captchas is "person" or "checkbox"`)
	case s.Uploads != "any" && s.Uploads != "folders" && s.Uploads != "refuse":
		return errors.New(`settings: uploads is "any", "folders" or "refuse"`)
	case s.Uploads == "folders" && len(s.UploadFolders) == 0:
		return errors.New(`settings: uploads "folders" needs upload_folders: the folders files may come from`)
	case slices.ContainsFunc(s.UploadFolders, func(folder string) bool { return !filepath.IsAbs(folder) && !strings.HasPrefix(folder, "~/") }):
		return errors.New("settings: upload_folders are full paths, or start with ~/")
	case s.Downloads != "refuse" && s.Downloads != "allow":
		return errors.New(`settings: downloads is "refuse" or "allow"`)
	case s.Screenshots != "file" && s.Screenshots != "show":
		return errors.New(`settings: screenshots is "file" or "show"`)
	case s.Sites.Ask != "session" && s.Sites.Ask != "each":
		return errors.New(`settings: sites.ask is "session" or "each"`)
	case s.Tabs.Open != "window" && s.Tabs.Open != "tab":
		return errors.New(`settings: tabs.open is "window" or "tab"`)
	case !validSites(s.Sites.Allow) || !validSites(s.Sites.Confirm):
		return errors.New(`settings: sites.allow and sites.confirm list sites by name, such as "bank.com", without https:// or a path`)
	case !slices.Contains(browser.Kinds, s.Browser.Kind):
		return fmt.Errorf("settings: browser.kind is one of %s", strings.Join(browser.Kinds, ", "))
	case s.Browser.Port < 1 || s.Browser.Port > 65535:
		return errors.New("settings: browser.port must be 1 to 65535")
	case s.Tabs.Max < 1 || s.Tabs.IdleMinutes < 0:
		return errors.New("settings: tabs.max must be 1 or more, and tabs.idle_minutes 0 (never) or more")
	case s.Program.TimeMs <= 0 || s.Program.Calls <= 0 || s.Program.Result <= 0 || s.Program.Parallel <= 0:
		return errors.New("settings: program limits must be above 0")
	}

	return nil
}

// siteName is a site as sites lists it: a host name, lowercase, such as bank.com or localhost.
var siteName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

func validSites(sites []string) bool {
	for _, site := range sites {
		if !siteName.MatchString(site) {
			return false
		}
	}

	return true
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
			Name: "settings", Summary: "read or change the settings", Minor: true,
			Description: "Returns the settings; given a part of them, changes that part for this session first (e.g. {timing: {pace: 0.5}}, " +
				"{guard: \"stop\"}, {site_gap_ms: [2000, 6000]}). Durations are milliseconds, [low, high] ranges are drawn at random. " +
				"Program limits, the browser, features, passwords, captchas, sites, uploads, downloads and screenshots are set only in settings.json.",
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

	switch {
	case changed.Features != s.sessionSettings.Features:
		return nil, errors.New("settings: features take effect in the next session: set them in settings.json")
	case changed.Passwords != s.sessionSettings.Passwords: // else a page that talks the agent round could turn a refusal off
		return nil, errors.New("settings: passwords is set only in settings.json")
	case changed.Captchas != s.sessionSettings.Captchas: // the person decides whether the agent clicks captchas
		return nil, errors.New("settings: captchas is set only in settings.json")
	case !slices.Equal(changed.Sites.Allow, s.sessionSettings.Sites.Allow) || !slices.Equal(changed.Sites.Confirm, s.sessionSettings.Sites.Confirm) ||
		changed.Sites.Ask != s.sessionSettings.Sites.Ask:
		return nil, errors.New("settings: sites is set only in settings.json")
	case changed.Uploads != s.sessionSettings.Uploads || !slices.Equal(changed.UploadFolders, s.sessionSettings.UploadFolders):
		return nil, errors.New("settings: uploads and upload_folders are set only in settings.json")
	case changed.Downloads != s.sessionSettings.Downloads:
		return nil, errors.New("settings: downloads is set only in settings.json")
	case changed.Screenshots != s.sessionSettings.Screenshots: // the guard cannot read a picture
		return nil, errors.New("settings: screenshots is set only in settings.json")
	case changed.Program != s.sessionSettings.Program || changed.Browser != s.sessionSettings.Browser:
		return nil, errors.New("settings: program limits and the browser take effect the next time browserfriend starts: set them in settings.json")
	}

	s.sessionSettings = changed
	if s.connection != nil {
		s.connection.SetTiming(changed.Timing)
	}

	return changed, nil
}
