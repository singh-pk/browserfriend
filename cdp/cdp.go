// Package cdp is a small DevTools Protocol client for an agent's own browser that leaves as few
// traces in the page as the protocol allows.
//
// Automation libraries (chromedp, Puppeteer, Playwright) send Runtime.enable on every tab they attach
// to. Pages can see that: the Runtime domain serializes console arguments, so a getter on an object
// passed to console.debug runs. rebrowser's bot detector reports it as runtimeEnableLeak, and it was the
// one failing check on a browser driven that way. This client never enables Runtime, Log, CSS or the
// Console domain. Scripts run in an isolated world (Page.createIsolatedWorld): they share the DOM with
// the page but not its JavaScript globals, so a page cannot see or wrap them. Input goes through
// Input.dispatch*, which the page receives as trusted events.
//
// The websocket and message encoding come from chromedp's remote package; the session layer is ours.
package cdp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/singh-pk/browserfriend/textutil"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

// ErrClosed: the websocket to the browser closed. The browser and its tabs may still be there: connect
// again and Attach to the tab.
var ErrClosed = errors.New("browser connection closed")

// Browser is one websocket connection to the browser.
type Browser struct {
	conn    *remote.Conn
	nextID  atomic.Int64
	mu      sync.Mutex
	pending map[int64]chan *cdproto.Message
	tabs    map[target.SessionID]*Tab
	closed  chan struct{}
	err     error
	opened  *Tabs  // the tabs this connection opens are recorded in
	ws      string // the browser's debugging address: the tabs it opens are recorded under it

	// Pace scales every delay of input on this connection's tabs: 1 is a person's pace (Connect),
	// tests run faster.
	Pace float64
	// InputAck is how long an input event may go unacknowledged before the tab counts as hidden.
	InputAck time.Duration
}

// Connect dials the browser's debugging websocket (webSocketDebuggerUrl from /json/version). The tabs
// the connection opens are recorded in tabs, so another connection on the same registry can close them
// (CloseLeftOpen), and its pages load through tabs' rewrite (the product's sandbox). tabs is required.
func Connect(ctx context.Context, wsURL string, tabs *Tabs) (*Browser, error) {
	if tabs == nil {
		return nil, errors.New("cdp: Connect needs a tab registry")
	}
	conn, err := remote.DialContext(ctx, wsURL)
	if err != nil {
		return nil, err
	}
	if os.Getenv("BF_CDP_LOG") != "" { // protocol log on stderr, for debugging
		conn.SetDebugf(func(format string, args ...any) {
			fmt.Fprintln(os.Stderr, time.Now().Format("15:04:05.000"), textutil.Shorten(fmt.Sprintf(format, args...), 300))
		})
	}
	b := &Browser{conn: conn, pending: map[int64]chan *cdproto.Message{}, tabs: map[target.SessionID]*Tab{}, closed: make(chan struct{}), opened: tabs, ws: wsURL, Pace: 1, InputAck: 8 * time.Second}
	go b.read()
	return b, nil
}

// Closed reports whether the websocket has closed.
func (b *Browser) Closed() bool {
	select {
	case <-b.closed:
		return true
	default:
		return false
	}
}

// Close closes the connection. Tabs opened through it stay open unless closed first.
func (b *Browser) Close() error {
	b.mu.Lock()
	tabs := make([]*Tab, 0, len(b.tabs))
	for _, t := range b.tabs {
		tabs = append(tabs, t)
	}
	b.mu.Unlock()
	for _, t := range tabs {
		t.forget()
	}
	return b.conn.Close()
}

func (b *Browser) read() {
	defer close(b.closed)
	for {
		msg := new(cdproto.Message)
		if err := b.conn.Read(context.Background(), msg); err != nil {
			if errors.Is(err, remote.ErrInvalidMessage) {
				continue
			}
			b.mu.Lock()
			b.err = err
			for id, ch := range b.pending {
				close(ch)
				delete(b.pending, id)
			}
			b.mu.Unlock()
			return
		}
		if msg.ID != 0 {
			b.mu.Lock()
			ch := b.pending[msg.ID]
			delete(b.pending, msg.ID)
			b.mu.Unlock()
			if ch != nil {
				ch <- msg
			}
			continue
		}
		b.mu.Lock()
		t := b.tabs[msg.SessionID]
		b.mu.Unlock()
		if t != nil {
			t.events.push(event{Method: string(msg.Method), Params: msg.Params})
		}
	}
}

// call sends a command, on a tab's session when session is not empty, and decodes the result.
func (b *Browser) call(ctx context.Context, session target.SessionID, method string, params, res any) error {
	id := b.nextID.Add(1)
	msg := &cdproto.Message{ID: id, SessionID: session, Method: cdproto.MethodType(method)}
	if params != nil {
		p, err := jsonv2.Marshal(params, chromedp.DefaultMarshalOptions)
		if err != nil {
			return err
		}
		msg.Params = p
	}
	ch := make(chan *cdproto.Message, 1)
	b.mu.Lock()
	if b.err != nil {
		b.mu.Unlock()
		return fmt.Errorf("%w: %w", ErrClosed, b.err)
	}
	b.pending[id] = ch
	b.mu.Unlock()
	if err := b.conn.Write(ctx, msg); err != nil {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return err
	}
	select {
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return ctx.Err()
	case r, ok := <-ch:
		if !ok {
			return ErrClosed
		}
		if r.Error != nil {
			return fmt.Errorf("%s: %s (%d)", method, r.Error.Message, r.Error.Code)
		}
		if res != nil && len(r.Result) > 0 {
			return jsonv2.Unmarshal(r.Result, res, chromedp.DefaultUnmarshalOptions)
		}
		return nil
	}
}

// Call sends a browser-level command (Target.*, Browser.*).
func (b *Browser) Call(ctx context.Context, method string, params, res any) error {
	return b.call(ctx, "", method, params, res)
}

type event struct {
	Method string
	Params jsonv2.Value
}

// queue is an unbounded event queue, so the reader never blocks on a slow handler.
type queue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	items  []event
	closed bool
}

func newQueue() *queue {
	q := &queue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *queue) push(e event) {
	q.mu.Lock()
	if !q.closed {
		q.items = append(q.items, e)
		q.cond.Signal()
	}
	q.mu.Unlock()
}

func (q *queue) pop() (event, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 && !q.closed {
		q.cond.Wait()
	}
	if len(q.items) == 0 {
		return event{}, false
	}
	e := q.items[0]
	q.items = q.items[1:]
	return e, true
}

func (q *queue) close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
}
