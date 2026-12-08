package cdp

import (
	"context"
	"time"
)

// Session is a tab of the server's own in the browser, on its own connection. Closing it closes only
// this tab.
type Session struct {
	browser *Browser
	Tab     *Tab
}

// Where a Session's tab opens.
type Where int

const (
	Background Where = iota // not rendered: no mouse or key input is acknowledged, fine for reading
	Front                   // a visible tab, for pages that scroll or type
)

// Open connects to the browser at wsURL and opens a tab there, recorded in tabs (see Connect).
func Open(ctx context.Context, wsURL string, where Where, tabs *Tabs) (*Session, error) {
	connectCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	browser, err := Connect(connectCtx, wsURL, tabs)
	if err != nil {
		return nil, err
	}

	tab, err := browser.NewTab(connectCtx, where == Background)
	if err != nil {
		browser.Close()
		return nil, err
	}

	return &Session{browser: browser, Tab: tab}, nil
}

// Close closes the tab and the connection.
func (s *Session) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	s.Tab.Close(ctx)
	s.browser.Close()
}
