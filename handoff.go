package browserfriend

import (
	"context"
	"errors"
	"slices"

	"github.com/chromedp/cdproto/target"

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

// TargetID is the browser's own id for the session's tab (t1, t2, ...), for code of the embedding
// program that works on the same tab over its own DevTools connection. ok is false for a tab the session
// does not have.
func (s *Session) TargetID(tab string) (id string, ok bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	id = s.targetIDs[tab]

	return id, id != ""
}

// Release hands the session's tab to the person where it is, as park does without bringing it forward:
// finish and Close leave it open. The session can still read and act on it.
func (s *Session) Release(tab string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	targetID := s.targetIDs[tab]
	if targetID == "" || s.connection == nil {
		return errors.New("there is no tab " + tab + ": tabs() lists the open ones")
	}

	s.connection.Release(target.ID(targetID)) // the tab list is the session's, kept across connections

	return nil
}

// Adopt gives a tab already open in the browser a short id in the session, so the session can read and
// act on it, such as a tab an earlier session handed to the person. The tab stays the person's: finish
// and Close leave it open. A tab the session already has keeps its id.
func (s *Session) Adopt(ctx context.Context, targetID string) (string, error) {
	s.mutex.Lock()
	for id, known := range s.targetIDs {
		if known == targetID {
			s.mutex.Unlock()
			return id, nil
		}
	}
	s.mutex.Unlock()

	connection, err := s.connect(ctx, false) // a browser started now could not hold the tab
	if err != nil {
		return "", err
	}

	open, err := pages(ctx, connection)
	if err != nil {
		return "", err
	}

	if !slices.ContainsFunc(open, func(page pageInfo) bool { return string(page.TargetID) == targetID }) {
		return "", errors.New("no tab " + targetID + " is open in the browser")
	}

	tab, err := connection.Attach(ctx, target.ID(targetID))
	if err != nil {
		return "", err
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	id := s.name(targetID)
	s.attached[id] = tab

	return id, nil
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
	s.saveRecordings()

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
