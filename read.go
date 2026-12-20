package browserfriend

import (
	"context"
	"fmt"
	"strconv"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/mcptool"
	"github.com/singh-pk/browserfriend/page"
)

// readFunctions are the functions that read: the tabs, a page's text and controls, its DOM, and the browser.
func (s *Session) readFunctions() []Function {
	return []Function{
		function(false, mcptool.Func{
			Name: "tabs", Summary: "the open tabs", Minor: true,
			Description: "The tabs this session opened: [{tab, url, title}].", Schema: none,
		}, s.tabs),

		function(false, mcptool.Func{
			Name: "snapshot", Summary: "what the page shows, with refs",
			Description: "The page as a person sees it: its visible text in reading order, each control in place as [name](ref) " +
				"(with its role unless a link, = \"value\", (state)). Hidden text is left out.",
			Schema: objectSchema(nil, mcptool.Object{
				"full":  mcptool.Object{"type": "boolean", "description": "The whole page, not only what is in view."},
				"links": mcptool.Object{"type": "boolean", "description": "Add each link's target after its ref."},
			}),
		}, s.snapshot),

		function(false, mcptool.Func{
			Name: "query", Summary: "run JavaScript on the page's DOM",
			Description: "Runs js, a function body, on the page's DOM in a world of its own (the page's scripts cannot see it) and returns its JSON " +
				"result: pull a list or table out in one call. ref(el) gives an element's ref for click and type, el(ref) the element of a ref. deep(css) finds matches inside " +
				"shadow roots too, closed ones included; shadow(el) is an element's shadow root. frame, a frame's ref from a snapshot, runs js in that frame, " +
				"one from another site included.",
			Schema: objectSchema([]string{"js"}, mcptool.Object{
				"js":    stringSchema(`e.g. return [...document.querySelectorAll('h2')].map(h => h.innerText)`),
				"frame": stringSchema("the ref of a frame, e.g. e4"),
			}),
		}, s.query),

		function(false, mcptool.Func{
			Name: "check", Summary: "what pages can see of the browser", Minor: true,
			Description: "Opens a blank tab and reports the signs anti-bot scripts read (webdriver, headless, plugins, languages, a DevTools client with Runtime on).",
			Schema:      none,
		}, s.check),
	}
}

// tabs lists the session's tabs in order, dropping those that are gone.
func (s *Session) tabs(ctx context.Context, _ struct{}) (any, error) {
	s.mutex.Lock()
	count := s.tabCount
	s.mutex.Unlock()

	out := []status{}

	for number := 1; number <= count; number++ {
		id := "t" + strconv.Itoa(number)

		tab, err := s.attach(ctx, id) // fails for a tab closed or gone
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

func (s *Session) snapshot(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	s.mutex.Lock()
	checkboxes := s.sessionSettings.Captchas == "checkbox"
	s.mutex.Unlock()

	snapshot, err := page.Read(ctx, tab, page.Options{Full: arguments.Full, Checkboxes: checkboxes})
	if err != nil {
		return nil, err
	}

	if snapshot.Captcha {
		s.sawCaptcha(snapshot.URL)

		if checkboxes {
			s.note("%s: the page shows a captcha: click its checkbox when the snapshot shows one, and wait a few seconds; a puzzle is for the person to solve in the browser window", id)
		} else {
			s.note("%s: the page shows a captcha; the person may need to solve it in the browser window", id)
		}
	}

	text := fmt.Sprintf("%s %s %q\n%s", id, snapshot.URL, snapshot.Title, snapshot.Text(arguments.Links))
	if snapshot.More {
		text += "(more below: scroll, or snapshot({full: true}))\n"
	}

	return s.screen(id, text)
}

func (s *Session) query(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	result, err := page.QueryIn(ctx, tab, arguments.Frame, arguments.Script)
	if err != nil {
		return nil, err
	}

	return s.screen(id, result)
}

func (s *Session) check(ctx context.Context, _ struct{}) (any, error) {
	webSocketURL, err := browser.Ensure(s.browserConfig())
	if err != nil {
		return nil, err
	}

	return browser.CheckAt(ctx, webSocketURL, s.registry)
}
