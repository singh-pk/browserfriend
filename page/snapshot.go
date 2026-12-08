package page

import (
	"context"
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/singh-pk/browserfriend/cdp"
)

//go:embed snapshot.js
var snapshotJS string

// Control is an element a person can act on, as a snapshot names it.
type Control struct {
	Ref   string `json:"ref"`
	Role  string `json:"role"`
	Name  string `json:"name"`
	Value string `json:"value"`
	State string `json:"state"`
	Href  string `json:"href"`
}

// Part is a run of text or one control: a snapshot line is a list of them.
type Part struct {
	Text    string
	Control *Control
}

// UnmarshalJSON reads a string as text and an object as a control.
func (p *Part) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &p.Text)
	}

	p.Control = new(Control)

	return json.Unmarshal(data, p.Control)
}

// Snapshot is what a person sees on the page: its visible text in reading order with the controls in
// place, whether it shows a captcha, and whether the page goes on below the viewport.
type Snapshot struct {
	URL     string   `json:"url"`
	Title   string   `json:"title"`
	Lines   [][]Part `json:"lines"`
	Captcha bool     `json:"captcha"`
	More    bool     `json:"more"`
}

// TakeSnapshot reads the page in the tab: only what is in the viewport unless full.
func TakeSnapshot(ctx context.Context, tab Tab, full bool) (Snapshot, error) {
	scope := "view"
	if full {
		scope = "full"
	}

	var snapshot Snapshot

	err := tab.Eval(ctx, "(() => { "+lib+"return ("+snapshotJS+")("+cdp.QuoteJS(scope)+"); })()", &snapshot)

	return snapshot, err
}

// Text is the snapshot as the model reads it: one line per line of the page, each control as
// [name](ref), with its role unless it is a link, its value and state, and with links its target.
func (s Snapshot) Text(links bool) string {
	var builder strings.Builder

	for _, line := range s.Lines {
		for _, part := range line {
			control := part.Control
			if control == nil {
				builder.WriteString(part.Text)
				continue
			}

			label := control.Name
			if control.Role != "link" {
				label = control.Role
				if control.Name != "" {
					label += ": " + control.Name
				}
			}

			if control.Value != "" {
				label += " = " + strconv.Quote(control.Value)
			}

			if control.State != "" {
				label += " (" + control.State + ")"
			}

			target := control.Ref
			if links && control.Href != "" {
				target += " " + control.Href
			}

			builder.WriteString("[" + label + "](" + target + ")")
		}

		builder.WriteByte('\n')
	}

	return builder.String()
}

// Query runs body, the body of a JavaScript function, in the tab's isolated world (the page's DOM, not
// its scripts) and returns its JSON result. ref(el) gives an element's ref, for ClickRef and the rest.
func Query(ctx context.Context, tab Tab, body string) (json.RawMessage, error) {
	var out json.RawMessage

	err := tab.Eval(ctx, "(() => { "+lib+"const ref = el => pageTools.ref(el); return (() => {\n"+body+"\n})(); })()", &out)
	if len(out) == 0 {
		out = json.RawMessage("null")
	}

	return out, err
}

// Upload puts files on the file input a snapshot named ref.
func Upload(ctx context.Context, tab *cdp.Tab, ref string, files []string) error {
	return tab.SetFiles(ctx, js("element", ref), files)
}
