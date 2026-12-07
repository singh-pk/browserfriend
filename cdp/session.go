package cdp

import (
	"context"
	"sync"
	"time"
)

// Session is a tab of the engine's own in the browser, on its own connection. It closes when its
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
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := Connect(cctx, wsURL, tabs)
	if err != nil {
		return nil, err
	}
	var t *Tab
	if where == Window {
		t, err = b.NewWindow(cctx)
	} else {
		t, err = b.NewTab(cctx, where == Background)
	}
	if err != nil {
		b.Close()
		return nil, err
	}
	s := &Session{Browser: b, Tab: t, stop: make(chan struct{})}
	go func() {
		select {
		case <-ctx.Done():
			s.Close()
		case <-s.stop:
		}
	}()
	return s, nil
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
