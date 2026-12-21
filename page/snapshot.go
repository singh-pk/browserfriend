package page

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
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

// Part is a run of text or one control: a snapshot line is a list of them. While a snapshot is read, a
// part can also be a frame from another origin, which TakeSnapshot reads and puts in its place.
type Part struct {
	Text    string
	Control *Control
	Frame   *FramePart
}

// FramePart is a frame from another origin: the ref of its iframe and its address.
type FramePart struct {
	Ref string `json:"frame"`
	Src string `json:"src"`
}

// UnmarshalJSON reads a string as text, an object with a frame as a frame, and any other object as a
// control.
func (p *Part) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &p.Text)
	}

	var frame FramePart
	if err := json.Unmarshal(data, &frame); err == nil && frame.Ref != "" {
		p.Frame = &frame
		return nil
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

// Frames from other origins a snapshot reads: at most this many, this deep. The rest are listed with
// their address.
const (
	maxFrames     = 8
	maxFrameDepth = 3
)

// Options say what a snapshot reads.
type Options struct {
	Full bool // the whole page, not only what is in the viewport
	// Checkboxes reads the frames of captchas that ask for a click on a checkbox (Turnstile, reCAPTCHA's
	// and hCaptcha's), so the agent can click it. Other captcha frames (puzzles) are never read.
	Checkboxes bool
}

// TakeSnapshot reads the page in the tab: only what is in the viewport unless full. Closed shadow roots
// are read as open ones, and frames from other origins in place, their controls' refs led by their
// iframe's (e4.e2: e2 in the frame of e4).
func TakeSnapshot(ctx context.Context, tab Tab, full bool) (Snapshot, error) {
	return Read(ctx, tab, Options{Full: full})
}

// Read is TakeSnapshot with options.
func Read(ctx context.Context, tab Tab, options Options) (Snapshot, error) {
	frames := maxFrames
	return snapshotOf(ctx, tab, options, "", 0, &frames)
}

func snapshotOf(ctx context.Context, tab Tab, options Options, prefix string, depth int, frames *int) (Snapshot, error) {
	var snapshot Snapshot

	revealClosed(ctx, tab)

	if err := tab.Eval(ctx, "(() => { "+lib+"return ("+snapshotJS+")("+cdp.QuoteJS(options.Full)+", "+cdp.QuoteJS(options.Checkboxes)+"); })()", &snapshot); err != nil {
		return snapshot, err
	}

	lines := make([][]Part, 0, len(snapshot.Lines))

	for _, line := range snapshot.Lines {
		if len(line) != 1 || line[0].Frame == nil {
			for _, part := range line {
				if part.Control != nil {
					part.Control.Ref = prefix + part.Control.Ref
				}
			}

			lines = append(lines, line)

			continue
		}

		mark := line[0].Frame
		// A frame that cannot be read, or shows nothing (an error page), is listed with its address.
		inner, err := frameSnapshot(ctx, tab, mark.Ref, options, prefix, depth, frames)
		if err != nil || len(inner.Lines) == 0 {
			lines = append(lines, []Part{{Text: "[frame from another site: " + mark.Src + "]"}})
			continue
		}

		snapshot.Captcha = snapshot.Captcha || inner.Captcha
		lines = append(lines, inner.Lines...)
	}

	snapshot.Lines = lines

	return snapshot, nil
}

// frameSnapshot reads the frame of the iframe ref in tab, when the limits allow.
func frameSnapshot(ctx context.Context, tab Tab, ref string, options Options, prefix string, depth int, frames *int) (Snapshot, error) {
	if depth >= maxFrameDepth || *frames <= 0 {
		return Snapshot{}, errors.New("too many frames")
	}

	*frames--

	frame, err := openFrame(ctx, tab, ref)
	if err != nil {
		return Snapshot{}, err
	}

	return snapshotOf(ctx, frame, options, prefix+ref+".", depth+1, frames)
}

// revealClosed hands the closed shadow roots in the document to its world (cdp.Tab.RevealClosed), in
// rounds, as a closed root can hold another. A tab that cannot (a test's fake) is read as it is.
func revealClosed(ctx context.Context, tab any) {
	revealer, ok := tab.(interface {
		RevealClosed(ctx context.Context, expression string) (int, error)
	})
	if !ok {
		return
	}

	for round := 0; round < 3; round++ {
		if found, err := revealer.RevealClosed(ctx, js("closedHosts", 200)); err != nil || found == 0 {
			return
		}
	}
}

// Text is the snapshot as the model reads it: one line per line of the page, each control as
// [name](ref), with its role unless it is a link, its value and state, and with links its target.
func (s Snapshot) Text(links bool) string {
	var builder strings.Builder

	for _, line := range s.TextLines(links) {
		builder.WriteString(line)
		builder.WriteByte('\n')
	}

	return builder.String()
}

// TextLines is Text as a list of lines.
func (s Snapshot) TextLines(links bool) []string {
	lines := make([]string, len(s.Lines))
	for i, line := range s.Lines {
		lines[i] = lineText(line, links)
	}

	return lines
}

// lineText is one line of Text, without its newline.
func lineText(line []Part, links bool) string {
	var builder strings.Builder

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

	return builder.String()
}

// Query runs body, the body of a JavaScript function, in the tab's isolated world (the page's DOM, not
// its scripts) and returns its JSON result. ref(el) gives an element's ref, for ClickRef and the rest, and
// el(ref) the element of a ref, null when it is gone. A ref in a frame (e4.e2) is the frame's to look up:
// Resolve gives the frame and the ref there, to Query in.
func Query(ctx context.Context, tab Tab, body string) (json.RawMessage, error) {
	return query(ctx, tab, "", body)
}

// deepUse is how a script asks for closed shadow roots: they are handed over only then, as finding them
// takes a walk of the page.
var deepUse = regexp.MustCompile(`\b(deep|shadow)\s*\(`)

// QueryIn is Query in the frame of the iframe frame names (e4, or e4.e2 for a frame inside it; empty for
// the tab itself), with deep(css), every match in the document and in the shadow roots in it, open or
// closed, and shadow(el), an element's shadow root, open or closed. Refs from ref(el) carry the frame's
// prefix, so click and type reach them, and el(ref) takes them with it.
func QueryIn(ctx context.Context, tab Tab, frame, body string) (json.RawMessage, error) {
	prefix := ""

	if frame != "" {
		target, _, err := Resolve(ctx, tab, frame+".e0")
		if err != nil {
			return nil, errors.New(frame + " is not a frame on the page now: take a new snapshot")
		}

		tab, prefix = target, frame+"."
	}

	if deepUse.MatchString(body) {
		revealClosed(ctx, tab)
	}

	return query(ctx, tab, prefix, deepTools+body)
}

// deepTools defines deep(css), every match in the document and in the shadow roots in it, open or
// closed, and shadow(el), an element's shadow root, open or closed.
const deepTools = `const shadow = el => pageTools.root(el);
const deep = (css, from = document) => { const found = [...from.querySelectorAll(css)];
  for (const element of from.querySelectorAll('*')) { const root = pageTools.root(element); if (root) found.push(...deep(css, root)); } return found; };
`

// query is Query with refs prefixed by prefix: ref(el) adds it, el(ref) takes it off.
func query(ctx context.Context, tab Tab, prefix, body string) (json.RawMessage, error) {
	var out json.RawMessage

	err := tab.Eval(ctx, scoped(prefix, body), &out)
	if len(out) == 0 {
		out = json.RawMessage("null")
	}

	return out, err
}

// scoped is the expression that runs body with the helper library, ref(el) and el(ref), refs prefixed by
// prefix.
func scoped(prefix, body string) string {
	quoted := cdp.QuoteJS(prefix)

	return "(() => { " + lib + "const ref = el => " + quoted + " + pageTools.ref(el);\n" +
		"const el = ref => { ref = String(ref); if (!ref.startsWith(" + quoted + ")) return null; ref = ref.slice(" + quoted + ".length); return ref.includes('.') ? null : pageTools.element(ref); };\n" +
		"return (() => {\n" + body + "\n})(); })()"
}

// Waiter is a tab that can wait on the page (cdp.Tab.WaitFor).
type Waiter interface {
	WaitFor(ctx context.Context, condition string) (bool, error)
}

// WaitFor runs body as QueryIn does on the tab itself, with ref(el), el(ref), deep(css) and shadow(el),
// until it returns a truthy value: now, and again each time the page changes (cdp.Tab.WaitFor), across a
// navigation too. It returns false when ctx ends first. A body that throws counts as not yet. deep(css)
// reaches the closed shadow roots of elements the page shows when the wait starts.
func WaitFor(ctx context.Context, tab Waiter, body string) (bool, error) {
	if deepUse.MatchString(body) {
		revealClosed(ctx, tab)
	}

	return tab.WaitFor(ctx, scoped("", deepTools+body))
}

// Upload puts files on the file input a snapshot named ref.
func Upload(ctx context.Context, tab Tab, ref string, files []string) error {
	target, ref, err := Resolve(ctx, tab, ref)
	if err != nil {
		return err
	}

	setter, ok := target.(interface {
		SetFiles(ctx context.Context, expression string, files []string) error
	})
	if !ok {
		return errors.New("this page cannot take files")
	}

	return setter.SetFiles(ctx, js("element", ref), files)
}
