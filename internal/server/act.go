package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/internal/clock"
	"github.com/singh-pk/browserfriend/mcptool"
	"github.com/singh-pk/browserfriend/page"
)

// addActs adds the functions that act on a page as a person would, each returning where the tab is
// after.
func (s *Server) addActs(sf *mcptool.Tool) {
	mcptool.Add(sf, mcptool.Func{
		Name: "open", Summary: "load a URL",
		Description: "Loads url in tab, or in a new tab (its own window) when tab is left out. Returns {tab, url, title}.",
		Schema:      obj([]string{"url"}, mcptool.Object{"url": str("http(s) address; https:// is added when it has no scheme.")}),
	}, s.open)

	mcptool.Add(sf, mcptool.Func{
		Name: "click", Summary: "click a control",
		Description: "Clicks the control like a person: scrolls it into view, clear of overlays. Returns {tab, url, title}.",
		Schema:      obj([]string{"ref"}, mcptool.Object{"ref": refArg}),
	}, s.click)

	mcptool.Add(sf, mcptool.Func{
		Name: "type", Summary: "type into a field",
		Description: "Clicks the field and types text key by key at a person's pace. Returns {tab, url, title}.",
		Schema: obj([]string{"ref", "text"}, mcptool.Object{
			"ref": refArg, "text": str("What to type; a newline is Shift+Enter."),
			"clear":  mcptool.Object{"type": "boolean", "description": "Empty the field first."},
			"submit": mcptool.Object{"type": "boolean", "description": "Press Enter after."},
		}),
	}, s.typeText)

	mcptool.Add(sf, mcptool.Func{
		Name: "select", Summary: "pick an option in a dropdown",
		Description: "Picks the option of a dropdown (a select) by its text, typing it as a person would on the focused dropdown. Returns {tab, url, title}.",
		Schema:      obj([]string{"ref", "option"}, mcptool.Object{"ref": refArg, "option": str("The option's text, or its start.")}),
	}, s.selectOption)

	keys := []string{"Enter", "Tab", "Backspace", "Escape", "Space", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Home", "End"}
	mcptool.Add(sf, mcptool.Func{
		Name: "press", Summary: "press a key",
		Description: "Presses a named key in the focused element. Returns {tab, url, title}.",
		Schema:      obj([]string{"key"}, mcptool.Object{"key": mcptool.Object{"type": "string", "enum": keys}}),
	}, s.press)

	mcptool.Add(sf, mcptool.Func{
		Name: "scroll", Summary: "scroll the page",
		Description: "Scrolls with the mouse wheel by dy pixels (negative is up). Returns {tab, url, title}.",
		Schema:      obj(nil, mcptool.Object{"dy": mcptool.Object{"type": "number", "description": "Pixels; 600 when left out."}}),
	}, s.scroll)

	mcptool.Add(sf, mcptool.Func{
		Name: "back", Summary: "go back a page",
		Description: "Goes back one page, as the back button does. Returns {tab, url, title}.", Schema: obj(nil, nil),
	}, s.back)

	mcptool.Add(sf, mcptool.Func{
		Name: "wait", Summary: "wait for text or time",
		Description: "Waits until the page shows text (up to 30 s), or for ms milliseconds. Returns {tab, url, title}.",
		Schema:      obj(nil, mcptool.Object{"text": str("Text to wait for."), "ms": mcptool.Object{"type": "integer", "minimum": 0, "maximum": 30000}}),
	}, s.wait)

	mcptool.Add(sf, mcptool.Func{
		Name: "upload", Summary: "put files on a file input",
		Description: "Puts local files on the file input, as choosing them in the file picker does. Returns {tab, url, title}.",
		Schema:      obj([]string{"ref", "files"}, mcptool.Object{"ref": refArg, "files": mcptool.Object{"type": "array", "items": mcptool.Object{"type": "string"}, "description": "Absolute paths."}}),
	}, s.upload)

	mcptool.Add(sf, mcptool.Func{
		Name: "close", Summary: "close a tab",
		Description: "Closes the tab.", Schema: obj([]string{"tab"}, mcptool.Object{"tab": str("The tab to close (t1...).")}),
	}, s.close)
}

func (s *Server) open(ctx context.Context, in args) (any, error) {
	u := in.URL
	if !strings.Contains(u, "://") {
		u = "https://" + u
	}
	if p, err := url.Parse(u); err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
		return nil, mcptool.Shown("open takes an http or https address")
	}

	var t *cdp.Tab
	var id string
	var err error
	if in.Tab == "" {
		t, id, err = s.newTab(ctx)
	} else {
		t, id, err = s.tab(ctx, in.Tab)
	}
	if err != nil {
		return nil, err
	}

	if err := s.pace(ctx, u); err != nil {
		return nil, err
	}
	if err := t.Open(ctx, u); err != nil {
		return nil, err
	}
	return s.settle(ctx, t, id)
}

// newTab opens a tab in a window of its own and makes it the current one.
func (s *Server) newTab(ctx context.Context) (*cdp.Tab, string, error) {
	b, err := s.browser(ctx)
	if err != nil {
		return nil, "", err
	}
	t, err := b.NewWindow(ctx)
	if err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	id := "t" + strconv.Itoa(s.n)
	s.ids[id], s.att[id], s.cur = string(t.TargetID), t, id
	return t, id, nil
}

// on clicks ref like a person (scrolled into view, clear of overlays) and returns the tab.
func (s *Server) on(ctx context.Context, tabID, ref string) (*cdp.Tab, string, error) {
	t, id, err := s.tab(ctx, tabID)
	if err != nil {
		return nil, "", err
	}
	ok, err := page.Driver{Tab: t}.ClickRef(ctx, ref)
	if err == nil && !ok {
		err = mcptool.Shown(ref + " is not on the page now: take a new snapshot")
	}
	return t, id, err
}

func (s *Server) click(ctx context.Context, in args) (any, error) {
	t, id, err := s.on(ctx, in.Tab, in.Ref)
	if err != nil {
		return nil, err
	}
	return s.settle(ctx, t, id)
}

// typeText is the type function (type is a Go keyword).
func (s *Server) typeText(ctx context.Context, in args) (any, error) {
	t, id, err := s.on(ctx, in.Tab, in.Ref)
	if err != nil {
		return nil, err
	}
	if in.Clear {
		if err := t.SelectAll(ctx); err != nil {
			return nil, err
		}
		if err := t.Press(ctx, "Backspace"); err != nil {
			return nil, err
		}
	}
	if err := t.Type(ctx, in.Text); err != nil {
		return nil, err
	}
	if in.Submit {
		if err := t.Press(ctx, "Enter"); err != nil {
			return nil, err
		}
	}
	return s.settle(ctx, t, id)
}

// selectOption is the select function (select is a Go keyword). It focuses the dropdown without a
// click (a click opens the list on some systems and not others, and an Enter on a closed list submits
// its form), then types the shortest start of the option's text no other option shares: the dropdown
// picks it as it is typed.
func (s *Server) selectOption(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}

	var pick struct {
		Type, Text string
		Options    []string
	}
	raw, err := page.Query(ctx, t, `const e = PG.el(`+cdp.QuoteJS(in.Ref)+`); if (!e || e.tagName !== 'SELECT') return null;
const opts = [...e.options].map(o => o.text.trim()), want = `+cdp.QuoteJS(strings.ToLower(in.Option))+`;
let i = opts.findIndex(o => o.toLowerCase() === want); if (i < 0) i = opts.findIndex(o => o.toLowerCase().startsWith(want));
if (i < 0) return {options: opts};
const lo = opts.map(o => o.toLowerCase()); let n = 1;
while (n < lo[i].length && lo.some((o, j) => j !== i && o.startsWith(lo[i].slice(0, n)))) n++;
e.focus(); return {type: opts[i].slice(0, n), text: opts[i]};`)
	if err == nil && string(raw) == "null" {
		err = mcptool.Shown(in.Ref + " is not a dropdown on the page now: take a new snapshot (for a custom dropdown, click it, then click the option)")
	}
	if err == nil {
		err = json.Unmarshal(raw, &pick)
	}
	if err == nil && pick.Text == "" {
		err = mcptool.Shown(fmt.Sprintf("no option %q; the options are %q", in.Option, pick.Options))
	}
	if err != nil {
		return nil, err
	}

	if err := t.Type(ctx, pick.Type); err != nil {
		return nil, err
	}
	got, err := page.Query(ctx, t, `return PG.el(`+cdp.QuoteJS(in.Ref)+`)?.selectedOptions[0]?.text.trim() ?? ''`)
	if err == nil && string(got) != strconv.Quote(pick.Text) {
		err = mcptool.Shown(fmt.Sprintf("typing %q did not pick %q (the dropdown shows %s)", pick.Type, pick.Text, got))
	}
	if err != nil {
		return nil, err
	}
	return s.settle(ctx, t, id)
}

func (s *Server) press(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}
	if err := t.Press(ctx, in.Key); err != nil {
		return nil, err
	}
	return s.settle(ctx, t, id)
}

func (s *Server) scroll(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}
	dy := 600.0
	if in.DeltaY != nil {
		dy = *in.DeltaY
	}
	if err := t.Wheel(ctx, dy); err != nil {
		return nil, err
	}
	if err := t.ScrollEnd(ctx); err != nil {
		return nil, err
	}
	return s.status(ctx, t, id)
}

func (s *Server) back(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}
	if err := t.Back(ctx); err != nil {
		return nil, mcptool.Shown(err.Error())
	}
	return s.status(ctx, t, id)
}

func (s *Server) wait(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}
	if in.Text == "" {
		if err := clock.Sleep(ctx, time.Duration(in.Milliseconds)*time.Millisecond); err != nil {
			return nil, err
		}
		return s.status(ctx, t, id)
	}

	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ok, err := t.WaitFor(wctx, "document.body && document.body.innerText.includes("+cdp.QuoteJS(in.Text)+")", nil)
	if err == nil && !ok {
		err = mcptool.Shown(fmt.Sprintf("%q did not appear within 30 s", in.Text))
	}
	if err != nil {
		return nil, err
	}
	return s.status(ctx, t, id)
}

func (s *Server) upload(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}
	if err := page.Upload(ctx, t, in.Ref, in.Files); err != nil {
		return nil, err
	}
	return s.status(ctx, t, id)
}

func (s *Server) close(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}
	err = t.Close(ctx)
	s.mu.Lock()
	delete(s.ids, id)
	delete(s.att, id)
	if s.cur == id {
		s.cur = ""
	}
	s.mu.Unlock()
	return "closed " + id, err
}
