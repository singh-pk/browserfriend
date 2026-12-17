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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

// errClosed: the websocket to the browser closed. The browser and its tabs may still be there: connect
// again and Attach to the tab.
var errClosed = errors.New("browser connection closed")

// Browser is one websocket connection to the browser.
type Browser struct {
	connection *remote.Conn
	nextID     atomic.Int64
	mutex      sync.Mutex
	pending    map[int64]chan *cdproto.Message
	tabs       map[target.SessionID]*Tab
	frames     map[target.SessionID]*Tab // sessions of frames interception attached, to their tab
	closed     chan struct{}
	err        error
	opened     *Tabs  // the tabs this connection opens are recorded in
	address    string // the browser's debugging address: the tabs it opens are recorded under it

	timing       atomic.Pointer[Timing]
	recording    atomic.Bool                  // tabs attached record their requests (RecordRequests)
	interception atomic.Pointer[Interception] // what tabs attached stop (Intercept)

	downloads      func(Download)      // hears of each download that ends (Downloads)
	downloading    map[string]Download // downloads under way, by id
	downloadFolder string              // where downloads are saved; "" refuses them
}

// Connect dials the browser's debugging websocket (webSocketDebuggerUrl from /json/version). The tabs
// the connection opens are recorded in tabs, so another connection on the same registry can close them
// (CloseOpened).
func Connect(ctx context.Context, wsURL string, tabs *Tabs) (*Browser, error) {
	connection, err := remote.DialContext(ctx, wsURL)
	if err != nil {
		return nil, err
	}

	if os.Getenv("BF_CDP_LOG") != "" { // protocol log on stderr, for debugging
		connection.SetDebugf(func(format string, args ...any) {
			line := fmt.Sprintf(format, args...)
			if len(line) > 300 {
				line = strings.ToValidUTF8(line[:300], "") + "…"
			}

			fmt.Fprintln(os.Stderr, time.Now().Format("15:04:05.000"), line)
		})
	}

	browser := &Browser{connection: connection, pending: map[int64]chan *cdproto.Message{}, tabs: map[target.SessionID]*Tab{}, frames: map[target.SessionID]*Tab{}, closed: make(chan struct{}), opened: tabs, address: wsURL}

	browser.SetTiming(DefaultTiming)
	go browser.read()

	return browser, nil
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
	b.mutex.Lock()

	tabs := make([]*Tab, 0, len(b.tabs))
	for _, tab := range b.tabs {
		tabs = append(tabs, tab)
	}
	b.mutex.Unlock()

	for _, tab := range tabs {
		tab.forget()
	}

	return b.connection.Close()
}

func (b *Browser) read() {
	defer close(b.closed)

	for {
		message := new(cdproto.Message)
		if err := b.connection.Read(context.Background(), message); err != nil {
			if errors.Is(err, remote.ErrInvalidMessage) {
				continue
			}

			// A message that does not parse (a key twice, say) came whole off the socket, so the
			// connection goes on: the call it answers fails, an event is dropped.
			var syntax *jsonv2.SyntacticError
			if errors.As(err, &syntax) {
				b.unreadable(message.ID, err)
				continue
			}

			b.mutex.Lock()

			b.err = err
			for id, replies := range b.pending {
				close(replies)
				delete(b.pending, id)
			}
			b.mutex.Unlock()

			return
		}

		if message.ID != 0 {
			b.mutex.Lock()
			replies := b.pending[message.ID]
			delete(b.pending, message.ID)
			b.mutex.Unlock()

			if replies != nil {
				replies <- message
			}

			continue
		}

		if message.SessionID == "" && strings.HasPrefix(string(message.Method), "Browser.download") {
			b.downloadEvent(string(message.Method), message.Params)
			continue
		}

		b.mutex.Lock()

		tab := b.tabs[message.SessionID]
		if tab == nil {
			tab = b.frames[message.SessionID] // a frame's session: its events go to its tab
		}
		b.mutex.Unlock()

		if tab != nil {
			tab.events.push(event{Method: string(message.Method), Params: message.Params, Session: message.SessionID})
		}
	}
}

// unreadable fails call id, if it is waiting, with err, the reason its reply could not be read.
func (b *Browser) unreadable(id int64, err error) {
	b.mutex.Lock()
	replies := b.pending[id]
	delete(b.pending, id)
	b.mutex.Unlock()

	if replies != nil {
		replies <- &cdproto.Message{ID: id, Error: &cdproto.Error{Code: -1, Message: "unreadable reply: " + err.Error()}}
	}
}

// call sends a command, on a tab's session when session is not empty, and decodes the result.
func (b *Browser) call(ctx context.Context, session target.SessionID, method string, params, result any) error {
	id := b.nextID.Add(1)
	message := &cdproto.Message{ID: id, SessionID: session, Method: cdproto.MethodType(method)}

	if params != nil {
		encoded, err := jsonv2.Marshal(params, chromedp.DefaultMarshalOptions)
		if err != nil {
			return err
		}

		message.Params = encoded
	}

	replies := make(chan *cdproto.Message, 1)

	b.mutex.Lock()
	if b.err != nil {
		b.mutex.Unlock()
		return fmt.Errorf("%w: %w", errClosed, b.err)
	}

	b.pending[id] = replies
	b.mutex.Unlock()

	if err := b.connection.Write(ctx, message); err != nil {
		b.mutex.Lock()
		delete(b.pending, id)
		b.mutex.Unlock()

		return err
	}

	select {
	case <-ctx.Done():
		b.mutex.Lock()
		delete(b.pending, id)
		b.mutex.Unlock()

		return ctx.Err()
	case answer, ok := <-replies:
		if !ok {
			b.mutex.Lock()
			defer b.mutex.Unlock()

			return fmt.Errorf("%w: %w", errClosed, b.err)
		}

		if answer.Error != nil {
			return fmt.Errorf("%s: %s (%d)", method, answer.Error.Message, answer.Error.Code)
		}

		if result != nil && len(answer.Result) > 0 {
			return jsonv2.Unmarshal(answer.Result, result, chromedp.DefaultUnmarshalOptions)
		}

		return nil
	}
}

// Call sends a browser-level command (Target.*, Browser.*).
func (b *Browser) Call(ctx context.Context, method string, params, result any) error {
	return b.call(ctx, "", method, params, result)
}

type event struct {
	Method  string
	Params  jsonv2.Value
	Session target.SessionID // the tab's own, or one of a frame in it
}

// queue is an unbounded event queue, so the reader never blocks on a slow handler.
type queue struct {
	mutex     sync.Mutex
	condition *sync.Cond
	items     []event
	closed    bool
}

func newQueue() *queue {
	created := &queue{}
	created.condition = sync.NewCond(&created.mutex)

	return created
}

func (q *queue) push(item event) {
	q.mutex.Lock()
	if !q.closed {
		q.items = append(q.items, item)
		q.condition.Signal()
	}
	q.mutex.Unlock()
}

func (q *queue) pop() (event, bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()

	for len(q.items) == 0 && !q.closed {
		q.condition.Wait()
	}

	if len(q.items) == 0 {
		return event{}, false
	}

	item := q.items[0]
	q.items = q.items[1:]

	return item, true
}

func (q *queue) close() {
	q.mutex.Lock()
	q.closed = true
	q.condition.Broadcast()
	q.mutex.Unlock()
}
