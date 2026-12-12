package browserfriend

import (
	"context"
	"sync"
	"time"
)

// A page that opens a pop-up window (a sign-in, an apply form) makes the browser bring that window to
// the front, taking the person's focus from whatever they are doing. Chrome does so once it has been the
// active app at least once, and no DevTools command stops it. While an action runs, keepFocus watches
// for the session's browser becoming the front app and gives the focus back to the app that had it
// (settings: return_focus). Where the system offers no way to tell (frontApp is 0), it does nothing.

// focusCheck is how often the front app is checked while an action runs.
const focusCheck = 100 * time.Millisecond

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

	return watchFocus(before, browserPID)
}

// watchFocus brings the app with pid person back to the front whenever the browser's process becomes the
// front app, until the returned function is called; it checks once more then.
func watchFocus(person, browserPID int) func() {
	done, finished := make(chan struct{}), make(chan struct{})

	giveBack := func() {
		if frontApp() == browserPID {
			bringForward(person)
		}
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
				giveBack()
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
