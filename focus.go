package browserfriend

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/chromedp/cdproto/target"
)

// A page that opens a pop-up window (a sign-in, an apply form) makes the browser bring that window to
// the front, taking the person's focus from whatever they are doing. Chrome does so once it has been the
// active app at least once, and no DevTools command stops it. While an action runs, keepFocus watches
// for the session's browser becoming the front app and gives the focus back to the app that had it
// (settings: return_focus). Where the system offers no way to tell (frontApp is 0), it does nothing.
//
// The person may switch to the browser themselves while an action runs, to watch it or to use another
// tab. A pop-up comes forward with no input from them, while their own switch is a click or a key (⌘-Tab)
// just before. So the browser in front with input from the person in the last personSwitch, and no new
// window, is their choice: it is left in front, and the watch ends for the rest of the action. A new
// window means a pop-up, whatever the person was doing: typing in their own app counts as input too.

const (
	// focusCheck is how often the front app is checked while an action runs.
	focusCheck = 100 * time.Millisecond
	// personSwitch is how recent the person's last input must be for the browser in front to be their
	// own choice. A check comes at most focusCheck after the switch, and ioreg takes a few milliseconds.
	personSwitch = time.Second
	// pagesCheck is every how many checks the pages are noted again while the browser is behind.
	pagesCheck = 10
	// longAgo is the input time when the system cannot tell: no switch is taken as the person's.
	longAgo = time.Duration(math.MaxInt64)
)

// keepFocus starts watching the front app for the action now beginning; the returned function ends the
// watch, and can be called more than once. Nothing is watched when the setting is off, when the person
// is using the session's browser themselves, or when the front app cannot be told.
func (s *Session) keepFocus(ctx context.Context) func() {
	s.mutex.Lock()
	on, connection := s.sessionSettings.ReturnFocus, s.connection
	s.mutex.Unlock()

	if !on || connection == nil {
		return func() {}
	}

	before := frontApp()
	if before == 0 {
		return func() {}
	}

	browserPID := s.browserProcess(ctx)
	if browserPID == 0 || browserPID == before {
		return func() {}
	}

	return watchFocus(before, browserPID, func() map[target.ID]bool {
		windowCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		return s.openPages(windowCtx)
	})
}

// watchFocus brings the app with pid person back to the front whenever the browser's process becomes the
// front app, until the returned function is called; it checks once more then. pages lists the browser's
// pages (nil when it cannot), to tell a pop-up from the person's own switch to the browser: when the
// browser is in front with no new page and the person's input just before, it is left there and the
// watch ends.
func watchFocus(person, browserPID int, pages func() map[target.ID]bool) func() {
	done, finished := make(chan struct{}), make(chan struct{})
	known := pages()

	// giveBack checks the front app once, and reports whether to go on watching. While the browser is
	// behind, the pages are noted again every so often, so that a tab the action opened in the background
	// is not taken for a pop-up when the person later switches to the browser.
	checks := 0
	giveBack := func() bool {
		if frontApp() != browserPID {
			if checks++; checks%pagesCheck == 0 {
				if now := pages(); now != nil {
					known = now
				}
			}

			return true
		}

		now, opened := pages(), false
		if known != nil && now != nil {
			for id := range now {
				opened = opened || !known[id]
			}
		}

		if now != nil {
			known = now
		}

		if !opened && sinceInput() < personSwitch {
			return false // the person chose the browser
		}

		bringForward(person)

		return true
	}

	go func() {
		defer close(finished)

		ticker := time.NewTicker(focusCheck)
		defer ticker.Stop()

		for {
			select {
			case <-done:
				giveBack()
				return
			case <-ticker.C:
				if !giveBack() {
					return
				}
			}
		}
	}()

	var once sync.Once

	return func() {
		once.Do(func() {
			close(done)
			<-finished
		})
	}
}

// browserProcess is the process id of the browser the session is connected to, asked once per
// connection; 0 when it cannot say.
func (s *Session) browserProcess(ctx context.Context) int {
	s.mutex.Lock()
	connection, known := s.connection, s.browserPID
	s.mutex.Unlock()

	if known.connection == connection && known.pid != 0 {
		return known.pid
	}

	var info struct {
		ProcessInfo []struct {
			Type string `json:"type"`
			ID   int    `json:"id"`
		} `json:"processInfo"`
	}
	if connection.Call(ctx, "SystemInfo.getProcessInfo", nil, &info) != nil {
		return 0
	}

	for _, process := range info.ProcessInfo {
		if process.Type == "browser" {
			s.mutex.Lock()
			s.browserPID.connection, s.browserPID.pid = connection, process.ID
			s.mutex.Unlock()

			return process.ID
		}
	}

	return 0
}
