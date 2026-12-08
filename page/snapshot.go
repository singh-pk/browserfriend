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
func (p *Part) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &p.Text)
	}
	p.Control = new(Control)
	return json.Unmarshal(b, p.Control)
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
func TakeSnapshot(ctx context.Context, t Tab, full bool) (Snapshot, error) {
	scope := "view"
	if full {
		scope = "full"
	}
	var s Snapshot
	err := t.Eval(ctx, "(() => { "+lib+"return ("+snapshotJS+")("+cdp.QuoteJS(scope)+"); })()", &s)
	return s, err
}

// Text is the snapshot as the model reads it: one line per line of the page, each control as
// [name](ref), with its role unless it is a link, its value and state, and with links its target.
func (s Snapshot) Text(links bool) string {
	var b strings.Builder
	for _, l := range s.Lines {
		for _, p := range l {
			c := p.Control
			if c == nil {
				b.WriteString(p.Text)
				continue
			}
			label := c.Name
			if c.Role != "link" {
				label = c.Role
				if c.Name != "" {
					label += ": " + c.Name
				}
			}
			if c.Value != "" {
				label += " = " + strconv.Quote(c.Value)
			}
			if c.State != "" {
				label += " (" + c.State + ")"
			}
			target := c.Ref
			if links && c.Href != "" {
				target += " " + c.Href
			}
			b.WriteString("[" + label + "](" + target + ")")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Query runs body, the body of a JavaScript function, in the tab's isolated world (the page's DOM, not
// its scripts) and returns its JSON result. ref(el) gives an element's ref, for ClickRef and the rest.
func Query(ctx context.Context, t Tab, body string) (json.RawMessage, error) {
	var out json.RawMessage
	err := t.Eval(ctx, "(() => { "+lib+"const ref = el => PG.ref(el); return (() => {\n"+body+"\n})(); })()", &out)
	if len(out) == 0 {
		out = json.RawMessage("null")
	}
	return out, err
}

// Upload puts files on the file input a snapshot named ref.
func Upload(ctx context.Context, t *cdp.Tab, ref string, files []string) error {
	return t.SetFiles(ctx, js("el", ref), files)
}
