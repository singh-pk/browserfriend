package server

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/mcptool"
	"github.com/singh-pk/browserfriend/page"
)

// addReads adds the functions that read: the tabs, a page's text and controls, its DOM, and the browser.
func (s *Server) addReads(sf *mcptool.Tool) {
	none := mcptool.Object{"type": "object", "properties": mcptool.Object{}}

	mcptool.Add(sf, mcptool.Func{
		Name: "tabs", Summary: "the open tabs",
		Description: "The tabs this session opened: [{tab, url, title}].", Schema: none,
	}, s.tabs)

	mcptool.Add(sf, mcptool.Func{
		Name: "snapshot", Summary: "what the page shows, with refs",
		Description: "The page as a person sees it: its visible text in reading order, each control in place as [name](ref) " +
			"(with its role unless a link, = \"value\", (state)). Hidden text is left out.",
		Schema: obj(nil, mcptool.Object{
			"full":  mcptool.Object{"type": "boolean", "description": "The whole page, not only what is in view."},
			"links": mcptool.Object{"type": "boolean", "description": "Add each link's target after its ref."},
		}),
	}, s.snapshot)

	mcptool.Add(sf, mcptool.Func{
		Name: "query", Summary: "run JavaScript on the page's DOM",
		Description: "Runs js, a function body, on the page's DOM in a world of its own (the page's scripts cannot see it) and returns its JSON " +
			"result: pull a list or table out in one call. ref(el) gives an element's ref for click and type.",
		Schema: obj([]string{"js"}, mcptool.Object{"js": str(`e.g. return [...document.querySelectorAll('h2')].map(h => h.innerText)`)}),
	}, s.query)

	mcptool.Add(sf, mcptool.Func{
		Name: "check", Summary: "what pages can see of the browser",
		Description: "Opens a blank tab and reports the signs anti-bot scripts read (webdriver, headless, plugins, languages, a DevTools client with Runtime on).",
		Schema:      none,
	}, s.check)
}

// tabs lists the session's tabs in order, dropping those that are gone.
func (s *Server) tabs(ctx context.Context, _ struct{}) (any, error) {
	s.mu.Lock()
	ids := make([]string, 0, len(s.ids))
	for id := range s.ids {
		ids = append(ids, id)
	}
	s.mu.Unlock()

	out := []status{}
	for _, id := range sorted(ids) {
		t, _, err := s.tab(ctx, id)
		if err != nil {
			s.mu.Lock()
			delete(s.ids, id)
			delete(s.att, id)
			s.mu.Unlock()
			continue
		}
		st, _ := s.status(ctx, t, id)
		out = append(out, st)
	}
	return out, nil
}

// sorted sorts tab ids by number, so t10 comes after t9.
func sorted(ids []string) []string {
	n := func(id string) int { v, _ := strconv.Atoi(strings.TrimPrefix(id, "t")); return v }
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && n(ids[j]) < n(ids[j-1]); j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
	return ids
}

func (s *Server) snapshot(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}
	sn, err := page.TakeSnapshot(ctx, t, in.Full)
	if err != nil {
		return nil, err
	}

	if sn.Captcha {
		s.sawCaptcha(sn.URL)
		s.note("%s: the page shows a captcha; the person may need to solve it in the browser window", id)
	}
	text := fmt.Sprintf("%s %s %q\n%s", id, sn.URL, sn.Title, sn.Text(in.Links))
	if sn.More {
		text += "(more below: scroll, or snapshot({full: true}))\n"
	}
	return s.screen(id, text)
}

func (s *Server) query(ctx context.Context, in args) (any, error) {
	t, id, err := s.tab(ctx, in.Tab)
	if err != nil {
		return nil, err
	}
	v, err := page.Query(ctx, t, in.Script)
	if err != nil {
		return nil, mcptool.Shown(err.Error())
	}
	return s.screen(id, v)
}

func (s *Server) check(ctx context.Context, _ struct{}) (any, error) {
	if _, err := s.browser(ctx); err != nil {
		return nil, err
	}
	return browser.CheckAt(ctx, browser.WebSocketURL(s.config()), s.reg)
}
