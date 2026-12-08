package cdp

import (
	"context"
	"sync"
	"time"
)

// Session is a tab of the server's own in the browser, on its own connection. It closes when its
// context ends or Close is called, and closing it closes only this tab.
type Session struct {
	Browser *Browser
	Tab     *Tab
	stop    chan struct{}
	once    sync.Once
}

// Where a Session's tab opens.
type Where int

const (
	Background Where = iota // not rendered: no mouse or key input is acknowledged, fine for reading
	Front                   // a visible tab, for pages that scroll or type
	Window                  // a tab in a window of its own, so several sites stay visible side by side
)

// Open connects to the browser at wsURL and opens a tab there, recorded in tabs (see Connect).
func Open(ctx context.Context, wsURL string, where Where, tabs *Tabs) (*Session, error) {
	connectCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	browser, err := Connect(connectCtx, wsURL, tabs)
	if err != nil {
		return nil, err
	}

	var tab *Tab
	if where == Window {
		tab, err = browser.NewWindow(connectCtx)
	} else {
		tab, err = browser.NewTab(connectCtx, where == Background)
	}

	if err != nil {
		browser.Close()
		return nil, err
	}

	session := &Session{Browser: browser, Tab: tab, stop: make(chan struct{})}

	go func() {
		select {
		case <-ctx.Done():
			session.Close()
		case <-session.stop:
		}
	}()

	return session, nil
}

// Close closes the tab and the connection (once).
func (s *Session) Close() {
	s.once.Do(func() {
		close(s.stop)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		s.Tab.Close(ctx)
		cancel()
		s.Browser.Close()
	})
}
