package browserfriend

import (
	"context"
	"slices"
	"strings"

	"github.com/chromedp/cdproto/target"

	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/mcptool"
)

// The sites settings keep the agent to the sites the person names (sites.allow) and stop a change sent
// to a site the person guards (sites.confirm) until the person says yes, once per site and session. The
// browser stops the requests themselves (cdp.Interception), so a click, a key, a form the page sends on
// its own and a script the agent runs are all stopped alike.

// With sites.ask "each", a yes is for the next program: nextProgram until a change goes through, inUse
// until that program ends.
const (
	nextProgram = "next"
	inUse       = "in use"
)

// confirmPrefix starts the id of the question about a guarded site: the site follows.
const confirmPrefix = "site:"

// interception is what the session's tabs stop, from the sites settings; nil when they name none.
func (s *Session) interception() *cdp.Interception {
	sites := s.sessionSettings.Sites
	if len(sites.Allow) == 0 && len(sites.Confirm) == 0 {
		return nil
	}

	return &cdp.Interception{Pages: len(sites.Allow) > 0, Sites: sites.Confirm, Decide: s.decide}
}

// decide lets a request a tab stopped go on, or notes why not and leaves the person a question.
func (s *Session) decide(tab *cdp.Tab, request cdp.Paused) bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	sites, host := s.sessionSettings.Sites, request.Host()
	name := s.shortID(string(tab.TargetID))

	if request.Page && !allowedSite(host, sites.Allow) {
		s.notes = append(s.notes, name+": did not load "+request.URL+": the person keeps the agent to "+strings.Join(sites.Allow, ", ")+" (sites.allow)")
		return false
	}

	site := guardedSite(host, sites.Confirm)
	if site == "" || request.Reading() {
		return true
	}

	switch s.siteAnswers[site] {
	case mcptool.Yes, inUse:
		return true
	case nextProgram:
		s.siteAnswers[site] = inUse

		return true
	case mcptool.No:
		s.notes = append(s.notes, name+": stopped a change sent to "+site+" ("+request.Method+" "+request.URL+"): the person said no to changes there this session")
		return false
	}

	s.notes = append(s.notes, name+": stopped a change sent to "+site+" ("+request.Method+" "+request.URL+"): the person approves changes there (sites.confirm)")

	id := confirmPrefix + site
	if !slices.ContainsFunc(s.questions, func(question mcptool.Question) bool { return question.ID == id }) {
		s.questions = append(s.questions, mcptool.Question{
			ID:      id,
			Message: "Your AI agent is sending a change to " + site + ", such as a form or a payment. Allow changes on " + site + " " + s.askFor() + "?",
		})
	}

	return false
}

// guardWindows applies sites.allow to windows the session's tabs opened, whose first page loaded
// before the session knew of them: one on a site the person does not allow is closed, and the others are
// attached, so what they load next is stopped as in any tab of the session's. names are the windows'
// short ids.
func (s *Session) guardWindows(ctx context.Context, windows []pageInfo, names map[target.ID]string) {
	s.mutex.Lock()
	allow, guarded := s.sessionSettings.Sites.Allow, s.interception() != nil
	s.mutex.Unlock()

	for _, window := range windows {
		id := names[window.TargetID]

		switch {
		case !guarded:
		case strings.HasPrefix(window.URL, "http") && !allowedSite(cdp.Paused{URL: window.URL}.Host(), allow):
			if err := s.closeTab(ctx, id); err == nil {
				s.note("closed %s: it opened on a site the person does not allow (sites.allow)", id)
			}
		default:
			s.attach(ctx, id)
		}
	}
}

// askFor is how long a yes holds, in the person's question (s.mutex held).
func (s *Session) askFor() string {
	if s.sessionSettings.Sites.Ask == "each" {
		return "this once"
	}

	return "for the rest of this session"
}

// pendingQuestions are the questions left for the person since the last call, for the tool to ask.
func (s *Session) pendingQuestions() []mcptool.Question {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	questions := s.questions
	s.questions = nil

	for site, answer := range s.siteAnswers { // the program a yes was for has ended (sites.ask "each")
		if answer == inUse {
			delete(s.siteAnswers, site)
		}
	}

	return questions
}

// answer takes the person's answer to a question decide left, and notes what it means for the agent.
func (s *Session) answer(id, answer string) {
	site, ok := strings.CutPrefix(id, confirmPrefix)
	if !ok {
		return
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	switch answer {
	case mcptool.Yes:
		if s.sessionSettings.Sites.Ask == "each" {
			s.siteAnswers[site] = nextProgram
			s.notes = append(s.notes, "the person allowed changes on "+site+" for the next program only: do the step again")

			break
		}

		s.siteAnswers[site] = answer
		s.notes = append(s.notes, "the person allowed changes on "+site+" for this session: do the step again")
	case mcptool.No:
		s.siteAnswers[site] = answer
		s.notes = append(s.notes, "the person said no to changes on "+site+": do not try again this session, and tell them what was not done")
	default:
		s.notes = append(s.notes, "changes on "+site+" stay stopped: this AI app cannot ask the person. Tell them what you were doing: "+
			"to let changes through, they take "+site+" off sites.confirm in settings.json")
	}
}

// allowedSite reports whether a page from host may load: allow names it, or names none.
func allowedSite(host string, allow []string) bool {
	return len(allow) == 0 || guardedSite(host, allow) != ""
}

// guardedSite is the site in sites that host is or is a subdomain of, or "".
func guardedSite(host string, sites []string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")

	for _, site := range sites {
		if host == site || strings.HasSuffix(host, "."+site) {
			return site
		}
	}

	return ""
}

// shortID is the session's short id of the tab targetID, or "a tab" (s.mutex held).
func (s *Session) shortID(targetID string) string {
	for id, target := range s.targetIDs {
		if target == targetID {
			return id
		}
	}

	return "a tab"
}
