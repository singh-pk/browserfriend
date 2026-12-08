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
func (s *Server) addReads(tool *mcptool.Tool) {
	none := mcptool.Object{"type": "object", "properties": mcptool.Object{}}

	mcptool.Add(tool, mcptool.Func{
		Name: "tabs", Summary: "the open tabs",
		Description: "The tabs this session opened: [{tab, url, title}].", Schema: none,
	}, s.tabs)

	mcptool.Add(tool, mcptool.Func{
		Name: "snapshot", Summary: "what the page shows, with refs",
		Description: "The page as a person sees it: its visible text in reading order, each control in place as [name](ref) " +
			"(with its role unless a link, = \"value\", (state)). Hidden text is left out.",
		Schema: objectSchema(nil, mcptool.Object{
			"full":  mcptool.Object{"type": "boolean", "description": "The whole page, not only what is in view."},
			"links": mcptool.Object{"type": "boolean", "description": "Add each link's target after its ref."},
		}),
	}, s.snapshot)

	mcptool.Add(tool, mcptool.Func{
		Name: "query", Summary: "run JavaScript on the page's DOM",
		Description: "Runs js, a function body, on the page's DOM in a world of its own (the page's scripts cannot see it) and returns its JSON " +
			"result: pull a list or table out in one call. ref(el) gives an element's ref for click and type.",
		Schema: objectSchema([]string{"js"}, mcptool.Object{"js": stringSchema(`e.g. return [...document.querySelectorAll('h2')].map(h => h.innerText)`)}),
	}, s.query)

	mcptool.Add(tool, mcptool.Func{
		Name: "check", Summary: "what pages can see of the browser",
		Description: "Opens a blank tab and reports the signs anti-bot scripts read (webdriver, headless, plugins, languages, a DevTools client with Runtime on).",
		Schema:      none,
	}, s.check)
}

// tabs lists the session's tabs in order, dropping those that are gone.
func (s *Server) tabs(ctx context.Context, _ struct{}) (any, error) {
	s.mutex.Lock()
	ids := make([]string, 0, len(s.targetIDs))
	for id := range s.targetIDs {
		ids = append(ids, id)
	}
	s.mutex.Unlock()

	out := []status{}
	for _, id := range sorted(ids) {
		tab, _, err := s.tab(ctx, id)
		if err != nil {
			s.mutex.Lock()
			delete(s.targetIDs, id)
			delete(s.attached, id)
			s.mutex.Unlock()
			continue
		}
		tabStatus, _ := s.status(ctx, tab, id)
		out = append(out, tabStatus)
	}

	return out, nil
}

// sorted sorts tab ids by number, so t10 comes after t9.
func sorted(ids []string) []string {
	number := func(id string) int { value, _ := strconv.Atoi(strings.TrimPrefix(id, "t")); return value }
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && number(ids[j]) < number(ids[j-1]); j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}

	return ids
}

func (s *Server) snapshot(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}
	snapshot, err := page.TakeSnapshot(ctx, tab, arguments.Full)
	if err != nil {
		return nil, err
	}

	if snapshot.Captcha {
		s.sawCaptcha(snapshot.URL)
		s.note("%s: the page shows a captcha; the person may need to solve it in the browser window", id)
	}

	text := fmt.Sprintf("%s %s %q\n%s", id, snapshot.URL, snapshot.Title, snapshot.Text(arguments.Links))
	if snapshot.More {
		text += "(more below: scroll, or snapshot({full: true}))\n"
	}

	return s.screen(id, text)
}

func (s *Server) query(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	result, err := page.Query(ctx, tab, arguments.Script)
	if err != nil {
		return nil, mcptool.Shown(err.Error())
	}

	return s.screen(id, result)
}

func (s *Server) check(ctx context.Context, _ struct{}) (any, error) {
	if _, err := s.browser(ctx); err != nil {
		return nil, err
	}

	return browser.CheckAt(ctx, browser.WebSocketURL(s.config()), s.registry)
}
