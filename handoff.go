package browserfriend

import (
	"context"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/mcptool"
)

// handoffFunctions are the functions that hand a tab to the person and end the session's work in the
// browser (features.session).
func (s *Session) handoffFunctions() []Function {
	return []Function{
		function(true, mcptool.Func{
			Name: "park", Summary: "hand a tab to the person",
			Description: "Brings the tab to the front for the person (to sign in, or solve a captcha) and leaves it open " +
				"when the session ends. It can still be read.",
			Schema: objectSchema(nil, mcptool.Object{}),
		}, s.park),

		function(true, mcptool.Func{
			Name: "finish", Summary: "close the session's tabs",
			Description: "Closes the tabs this session opened, except parked ones, and the browser when the session started it " +
				"and nothing is left open for the person.",
			Schema: none,
		}, s.finish),
	}
}

func (s *Session) park(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	connection, err := s.browser(ctx)
	if err != nil {
		return nil, err
	}

	if err := connection.Park(ctx, tab.TargetID); err != nil {
		return nil, err
	}

	return id + " is the person's now: it stays open when the session ends", nil
}

func (s *Session) finish(ctx context.Context, _ struct{}) (any, error) {
	s.mutex.Lock()
	connection := s.connection
	s.targetIDs, s.attached, s.currentTab = map[string]string{}, map[string]*cdp.Tab{}, ""
	s.mutex.Unlock()

	if connection == nil || connection.Closed() {
		return "the session has no tabs open", nil
	}

	closed, err := browser.Finish(ctx, s.browserConfig(), connection)
	if err != nil || !closed {
		return "closed the session's tabs; the browser stays open for the person", err
	}

	connection.Close()

	return "closed the session's tabs and the browser", nil
}
