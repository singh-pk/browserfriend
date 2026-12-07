// Package capture opens a tab in a session's browser that keeps the JSON responses a site's own pages
// fetch (network capture, read from the browser's own network log, never by calling the site), and
// drives it like a person: navigation, wheel scrolling, clicks and real keystrokes.
package capture

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/network"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/page"
)

// Captured is one response the tab kept: a JSON body fetched by the page, or only the status of a
// response that says the account is limited or signed out (401, 429, or the non-standard 999 some sites send).
type Captured struct {
	URL    string
	Status int
	Body   []byte
}

// Page is a tab with network capture.
type Page interface {
	Navigate(ctx context.Context, url string) error
	// Scroll scrolls by dy CSS pixels with the mouse wheel at a point given as fractions of the viewport.
	Scroll(ctx context.Context, dy int, fx, fy float64) error
	// State returns the tab's current URL and title.
	State(ctx context.Context) (url, title string, err error)
	// Drain returns the responses captured since the last Drain or Await.
	Drain() []Captured
	// Await is Drain once there is at least one: it waits until a response is kept, or returns nil when
	// ctx ends or Close is called. It cannot tell the tab or the browser was closed, so pass a ctx with a
	// deadline.
	Await(ctx context.Context) []Captured
	// Close closes the tab and drops the connection. The browser stays open.
	Close()
	// EvalJSON evaluates expr (which returns a JSON string) in an isolated world.
	EvalJSON(ctx context.Context, expr string) ([]byte, error)
	// WaitJSON evaluates expr each time the DOM changes until ready (a JavaScript function of the
	// parsed result) holds, and returns that result.
	WaitJSON(ctx context.Context, expr, ready string) ([]byte, error)
	// WaitAway waits until the tab has left from.
	WaitAway(ctx context.Context, from string) bool
	// Clicks and keystrokes: a site is used through its own controls, like a person would.
	ClickCSS(ctx context.Context, css string, nth int) (bool, error)
	ClickWhere(ctx context.Context, css, match string) (bool, error)
	TypeKeys(ctx context.Context, text string) error
	PressKey(ctx context.Context, name string) error
	ClearField(ctx context.Context) error
	Back(ctx context.Context) error
}

// cdpPage is the capturing tab: network capture of the responses keep wants, wheel scrolling.
type cdpPage struct {
	*cdp.Session
	ctx    context.Context
	cancel context.CancelFunc
	keep   func(url string) bool // which responses are kept

	mu      sync.Mutex
	pending map[network.RequestID]network.Response
	out     []Captured
	kept    chan struct{} // signalled when out gains a response
	wg      sync.WaitGroup
}

// maxBody: responses larger than this are not read (timelines are well under 2 MB).
const maxBody = 8 << 20

// errNoFilter: a capturing tab needs a filter saying which responses to keep.
var errNoFilter = errors.New("capture: no response filter (keep is nil)")

// OpenBrowser attaches to the session's browser c (starting it when it is not running) and opens a new
// tab, recorded in tabs (whose sandbox its pages load through), that keeps the responses whose URL keep
// accepts.
func OpenBrowser(ctx context.Context, c browser.Config, keep func(url string) bool, tabs *cdp.Tabs) (Page, error) {
	if keep == nil {
		return nil, errNoFilter
	}
	ws, err := browser.Ensure(c)
	if err != nil {
		return nil, err
	}
	return OpenTab(ctx, ws, keep, tabs)
}

// OpenTab attaches to the browser at wsURL (one the caller already started or checked) and opens a new
// tab, recorded in tabs, that keeps the responses whose URL keep accepts.
func OpenTab(ctx context.Context, wsURL string, keep func(url string) bool, tabs *cdp.Tabs) (Page, error) {
	if keep == nil {
		return nil, errNoFilter
	}
	pctx, cancel := context.WithCancel(ctx)
	et, err := cdp.Open(pctx, wsURL, cdp.Window, tabs)
	if err != nil {
		cancel()
		return nil, err
	}
	pg := &cdpPage{Session: et, ctx: pctx, cancel: cancel, keep: keep, pending: map[network.RequestID]network.Response{}, kept: make(chan struct{}, 1)}
	et.Tab.On(pg.onEvent)
	ectx, ecancel := context.WithTimeout(pctx, 10*time.Second)
	defer ecancel()
	if err := et.Tab.Call(ectx, "Network.enable", map[string]any{"maxTotalBufferSize": 64 << 20, "maxResourceBufferSize": maxBody}, nil); err != nil {
		pg.Close()
		return nil, err
	}
	return pg, nil
}

// onEvent runs on the tab's event goroutine: it must return fast and send commands only from its own
// goroutines.
func (pg *cdpPage) onEvent(method string, params jsonv2.Value) {
	switch method {
	case "Network.responseReceived":
		var e network.EventResponseReceived
		if cdp.Decode(params, &e) != nil || e.Response == nil || !pg.keep(e.Response.URL) {
			return
		}
		r := *e.Response
		status := int(r.Status)
		if status == 429 || status == 999 || status == 401 {
			pg.add(Captured{URL: r.URL, Status: status})
			return
		}
		if (e.Type == network.ResourceTypeXHR || e.Type == network.ResourceTypeFetch) && strings.Contains(strings.ToLower(r.MimeType), "json") {
			pg.mu.Lock()
			pg.pending[e.RequestID] = r
			pg.mu.Unlock()
		}
	case "Network.loadingFailed":
		var e network.EventLoadingFailed
		if cdp.Decode(params, &e) == nil {
			pg.mu.Lock()
			delete(pg.pending, e.RequestID)
			pg.mu.Unlock()
		}
	case "Network.loadingFinished":
		var e network.EventLoadingFinished
		if cdp.Decode(params, &e) != nil {
			return
		}
		pg.mu.Lock()
		r, ok := pg.pending[e.RequestID]
		delete(pg.pending, e.RequestID)
		pg.mu.Unlock()
		if !ok || e.EncodedDataLength > maxBody*2 {
			return
		}
		id := e.RequestID
		pg.wg.Add(1)
		go func() {
			defer pg.wg.Done()
			cctx, cancel := context.WithTimeout(pg.ctx, 15*time.Second)
			defer cancel()
			var body struct {
				Body   string `json:"body"`
				Base64 bool   `json:"base64Encoded"`
			}
			err := pg.Tab.Call(cctx, "Network.getResponseBody", map[string]any{"requestId": id}, &body)
			if err != nil {
				return
			}
			data := []byte(body.Body)
			if body.Base64 {
				if data, err = base64.StdEncoding.DecodeString(body.Body); err != nil {
					return
				}
			}
			pg.add(Captured{URL: r.URL, Status: int(r.Status), Body: data})
		}()
	}
}

// within bounds one call by the caller's ctx, the page's own life and d.
func (pg *cdpPage) within(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	c, cancel := context.WithTimeout(ctx, d)
	stop := context.AfterFunc(pg.ctx, cancel)
	return c, func() { stop(); cancel() }
}

func (pg *cdpPage) Navigate(ctx context.Context, u string) error {
	nctx, cancel := pg.within(ctx, 45*time.Second)
	defer cancel()
	err := pg.Tab.Navigate(nctx, u)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil // a page that keeps loading still serves its data
	}
	return err
}

func (pg *cdpPage) Scroll(ctx context.Context, dy int, fx, fy float64) error {
	sctx, cancel := pg.within(ctx, 15*time.Second)
	defer cancel()
	var size []float64
	if err := pg.Tab.Eval(sctx, `[window.innerWidth, window.innerHeight]`, &size); err != nil || len(size) < 2 {
		size = []float64{1200, 800}
	}
	if err := pg.Tab.MoveTo(sctx, size[0]*fx, size[1]*fy); err != nil {
		return err
	}
	return pg.Tab.Wheel(sctx, float64(dy))
}

func (pg *cdpPage) State(ctx context.Context) (string, string, error) {
	sctx, cancel := pg.within(ctx, 10*time.Second)
	defer cancel()
	var v []string
	if err := pg.Tab.Eval(sctx, `[location.href, document.title]`, &v); err != nil || len(v) < 2 {
		return "", "", err
	}
	return v[0], v[1], nil
}

// WaitJSON waits, on DOM changes, until ready holds for expr's parsed result and returns it.
func (pg *cdpPage) WaitJSON(ctx context.Context, expr, ready string) ([]byte, error) {
	var out string
	ok, err := pg.Tab.WaitFor(ctx, "(() => { const s = "+expr+"; return ("+ready+")(JSON.parse(s)) ? s : null; })()", &out)
	if err != nil || !ok {
		return nil, err
	}
	return []byte(out), nil
}

// WaitAway waits until the tab has left from (a click opened another page, or Back went back).
func (pg *cdpPage) WaitAway(ctx context.Context, from string) bool {
	ok, _ := pg.Tab.WaitFor(ctx, "location.href !== "+cdp.JS(from), nil)
	return ok
}

// EvalJSON evaluates expr (which returns a JSON string) in the tab's isolated world.
func (pg *cdpPage) EvalJSON(ctx context.Context, expr string) ([]byte, error) {
	ectx, cancel := pg.within(ctx, 10*time.Second)
	defer cancel()
	var s string
	if err := pg.Tab.Eval(ectx, expr, &s); err != nil {
		return nil, err
	}
	return []byte(s), nil
}

// add keeps a response and wakes an Await.
func (pg *cdpPage) add(c Captured) {
	pg.mu.Lock()
	pg.out = append(pg.out, c)
	pg.mu.Unlock()
	select {
	case pg.kept <- struct{}{}:
	default: // a signal is already waiting
	}
}

func (pg *cdpPage) Await(ctx context.Context) []Captured {
	for {
		if out := pg.Drain(); len(out) > 0 {
			return out
		}
		select {
		case <-pg.kept:
		case <-ctx.Done():
			return nil
		case <-pg.ctx.Done(): // the page was closed
			return nil
		}
	}
}

func (pg *cdpPage) Drain() []Captured {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	out := pg.out
	pg.out = nil
	return out
}

// Close closes the capturing tab and drops the connection. The browser stays open.
func (pg *cdpPage) Close() {
	done := make(chan struct{})
	go func() { pg.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	pg.Session.Close()
	pg.cancel()
}

// ClickCSS clicks the nth visible element matching css like a person (page.Driver.ClickCSS).
func (pg *cdpPage) ClickCSS(ctx context.Context, css string, nth int) (bool, error) {
	cctx, cancel := pg.within(ctx, 30*time.Second)
	defer cancel()
	return page.Driver{T: pg.Tab}.ClickCSS(cctx, css, nth)
}

// ClickWhere clicks the first visible element matching css that match accepts (page.Driver.ClickWhere).
func (pg *cdpPage) ClickWhere(ctx context.Context, css, match string) (bool, error) {
	cctx, cancel := pg.within(ctx, 30*time.Second)
	defer cancel()
	return page.Driver{T: pg.Tab}.ClickWhere(cctx, css, match)
}

// TypeKeys types text into the focused field with real key events.
func (pg *cdpPage) TypeKeys(ctx context.Context, text string) error {
	tctx, cancel := pg.within(ctx, 2*time.Minute)
	defer cancel()
	return pg.Tab.Type(tctx, text)
}

// PressKey presses a named key (Enter, Tab, Backspace, Escape...).
func (pg *cdpPage) PressKey(ctx context.Context, name string) error {
	kctx, cancel := pg.within(ctx, 10*time.Second)
	defer cancel()
	return pg.Tab.Press(kctx, name)
}

// ClearField empties the focused field: select all, then Backspace.
func (pg *cdpPage) ClearField(ctx context.Context) error {
	kctx, cancel := pg.within(ctx, 10*time.Second)
	defer cancel()
	if err := pg.Tab.SelectAll(kctx); err != nil {
		return err
	}
	return pg.Tab.Press(kctx, "Backspace")
}

// Back goes one step back in the tab's history, as the browser's back button does.
func (pg *cdpPage) Back(ctx context.Context) error {
	bctx, cancel := pg.within(ctx, 30*time.Second)
	defer cancel()
	var hist struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			ID int `json:"id"`
		} `json:"entries"`
	}
	if err := pg.Tab.Call(bctx, "Page.getNavigationHistory", nil, &hist); err != nil {
		return err
	}
	if hist.CurrentIndex < 1 || hist.CurrentIndex > len(hist.Entries)-1 {
		return nil
	}
	from, _, _ := pg.State(bctx)
	if err := pg.Tab.Call(bctx, "Page.navigateToHistoryEntry", map[string]any{"entryId": hist.Entries[hist.CurrentIndex-1].ID}, nil); err != nil {
		return err
	}
	pg.WaitAway(bctx, from)
	return nil
}
