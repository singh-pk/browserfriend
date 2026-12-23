package cdp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"

	"github.com/singh-pk/browserfriend/humanize"
)

// Tab is one page target the server opened, on its own flat session.
type Tab struct {
	browser  *Browser
	session  target.SessionID
	TargetID target.ID
	events   *queue

	mutex sync.Mutex
	world runtime.ExecutionContextID // isolated world in the current document, 0 when unknown

	frames   map[cdp.FrameID]*Frame // frames of the current document read so far (see Frame)
	children []target.SessionID     // sessions of frames in processes of their own
	ready    chan struct{}          // DOMContentLoaded: the document can be read
	loading  bool                   // the page started loading a new document that cannot be read yet
	shown    time.Time              // when the page loaded or last showed more (Look)

	mouseX, mouseY float64          // where the pointer was left: the next path starts there
	typing         *humanize.Typist // typing session, see typist

	dialogs []string // dialogs the page opened, answered automatically

	requests []Request // the latest network requests, when the connection records them
	failed   int       // requests that failed since Failed was last called

	screencast func(png []byte, at time.Time) // takes each frame while a Screencast runs
}

// NewTab opens a blank tab of its own (in the background when asked) and attaches to it. Only the
// Page domain is enabled (load events and frames), and Network when the connection records requests;
// never Runtime. A foreground tab is the visible tab
// of the browser's current window but does not raise the window or take the person's focus.
func (b *Browser) NewTab(ctx context.Context, background bool) (*Tab, error) {
	params := map[string]any{"url": "about:blank", "background": background}
	if !background {
		params["focus"] = false
	}

	return b.create(ctx, params)
}

// NewWindow opens a blank tab in a window of its own and attaches to it, without raising the window or
// taking the person's focus. Parallel work uses one window per worker: a window's active tab takes input
// even while another window is in front (the browser is launched so covered windows are not treated as
// hidden), where a background tab would not.
func (b *Browser) NewWindow(ctx context.Context) (*Tab, error) {
	return b.create(ctx, map[string]any{"url": "about:blank", "newWindow": true, "focus": false})
}

func (b *Browser) create(ctx context.Context, params map[string]any) (*Tab, error) {
	var created struct {
		TargetID target.ID `json:"targetId"`
	}
	if err := b.Call(ctx, "Target.createTarget", params, &created); err != nil {
		return nil, err
	}

	b.opened.add(b.address, created.TargetID)

	tab, err := b.Attach(ctx, created.TargetID)
	if err != nil {
		b.opened.drop(created.TargetID)
		b.Call(ctx, "Target.closeTarget", map[string]any{"targetId": created.TargetID}, nil)

		return nil, err
	}

	return tab, nil
}

// ErrTabGone: the tab Attach was asked for cannot be attached (closed, or never there).
var ErrTabGone = errors.New("is gone (closed?)")

// Attach attaches to a page target that is already open (such as a tab the server opened in an earlier
// call), with the same rules as NewTab. A tab it cannot attach to is reported as ErrTabGone.
func (b *Browser) Attach(ctx context.Context, id target.ID) (*Tab, error) {
	var attached struct {
		SessionID target.SessionID `json:"sessionId"`
	}
	if err := b.Call(ctx, "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, &attached); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTabGone, err)
	}

	tab := &Tab{browser: b, session: attached.SessionID, TargetID: id, events: newQueue(), ready: make(chan struct{}, 1), mouseX: 200, mouseY: 200}
	b.mutex.Lock()
	b.tabs[attached.SessionID] = tab
	b.mutex.Unlock()

	go tab.dispatch()

	if err := tab.Call(ctx, "Page.enable", nil, nil); err != nil {
		tab.Detach(ctx)
		return nil, err
	}

	if b.recording.Load() {
		if err := tab.Call(ctx, "Network.enable", map[string]any{"maxTotalBufferSize": 16 << 20, "maxResourceBufferSize": 4 << 20}, nil); err != nil {
			tab.Detach(ctx)
			return nil, err
		}
	}

	if err := tab.intercept(ctx, tab.session); err != nil {
		tab.Detach(ctx)
		return nil, err
	}

	// Tabs open without taking the person's focus, and Chrome holds keys, clicks and scrolls for a page
	// that is not focused. This makes the page act focused, as it would with its window in front. It
	// lasts only as long as this session, so every attach sets it.
	if err := tab.Call(ctx, "Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}, nil); err != nil {
		tab.Detach(ctx)
		return nil, err
	}

	return tab, nil
}

// Detach drops the session and leaves the tab open.
func (t *Tab) Detach(ctx context.Context) error {
	t.detachFrames(ctx)
	t.forget()

	return t.browser.Call(ctx, "Target.detachFromTarget", map[string]any{"sessionId": t.session}, nil)
}

// show makes the tab render, so it takes input, without taking the person's focus: a minimised window
// is restored in place. A tab hidden behind another tab of its window stays hidden (bringing it forward
// would raise its window over the person's work), and show reports ErrHidden.
func (t *Tab) show(ctx context.Context) error {
	t.browser.unminimize(ctx, t.TargetID)

	var state string
	if err := t.Eval(ctx, `document.visibilityState`, &state); err != nil {
		return err
	}

	if state != "visible" {
		return ErrHidden
	}

	return nil
}

// unminimize restores the window of tab id in place when it is minimised; errors are ignored, as the
// caller's next step reports a window that still takes no input.
func (b *Browser) unminimize(ctx context.Context, id target.ID) {
	var window struct {
		WindowID int64 `json:"windowId"`
		Bounds   struct {
			WindowState string `json:"windowState"`
		} `json:"bounds"`
	}
	if err := b.Call(ctx, "Browser.getWindowForTarget", map[string]any{"targetId": id}, &window); err == nil && window.Bounds.WindowState == "minimized" {
		b.Call(ctx, "Browser.setWindowBounds", map[string]any{"windowId": window.WindowID, "bounds": map[string]any{"windowState": "normal"}}, nil)
	}
}

// Adopt counts tab id, one the process's own action opened (such as a pop-up window from a click), as
// one of its tabs, so CloseOpened closes it with the rest.
func (b *Browser) Adopt(id target.ID) { b.opened.add(b.address, id) }

// Release hands tab id to the person where it is, without bringing it forward: CloseOpened leaves it
// open.
func (b *Browser) Release(id target.ID) { b.opened.drop(id) }

// Owns reports whether tab id is in the connection's registry: closed when the process ends, not
// released, parked or adopted.
func (b *Browser) Owns(id target.ID) bool { return b.opened.owns(b.address, id) }

// Park releases tab id with its window brought to the front and the tab showing.
func (b *Browser) Park(ctx context.Context, id target.ID) error {
	b.Release(id)
	b.unminimize(ctx, id)

	return b.Call(ctx, "Target.activateTarget", map[string]any{"targetId": id}, nil)
}

func (t *Tab) dispatch() {
	for {
		received, ok := t.events.pop()
		if !ok {
			return
		}

		switch received.Method {
		case "Page.domContentEventFired":
			// Not the load event too: an Open that returned at DOMContentLoaded would leave the load
			// event that follows as a signal the next document is ready.
			t.setLoading(false)
			t.Shown()
			signal(t.ready)
		case "Page.frameStartedLoading", "Page.frameStoppedLoading":
			// The page's own frame (its id is the target's) starts a new document: a link clicked,
			// a form sent. One that stops without a document (a download, a 204) wakes the wait too.
			var frame struct {
				FrameID string `json:"frameId"`
			}
			if jsonv2.Unmarshal(received.Params, &frame) != nil || frame.FrameID != string(t.TargetID) {
				continue
			}

			if received.Method == "Page.frameStartedLoading" {
				drain(t.ready)
				t.setLoading(true)
			} else if t.Loading() {
				t.setLoading(false)
				signal(t.ready)
			}
		case "Page.javascriptDialogOpening":
			// A dialog blocks the page until answered. Alerts are acknowledged; confirm, prompt and
			// "leave site?" are declined, so nothing is agreed to on the person's behalf.
			var dialog page.EventJavascriptDialogOpening
			jsonv2.Unmarshal(received.Params, &dialog, chromedp.DefaultUnmarshalOptions)
			t.mutex.Lock()
			t.dialogs = append(t.dialogs, dialog.Type.String()+": "+dialog.Message)
			t.mutex.Unlock()

			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				t.Call(ctx, "Page.handleJavaScriptDialog", map[string]any{"accept": dialog.Type == page.DialogTypeAlert}, nil)
			}()
		case "Network.requestWillBeSent", "Network.responseReceived", "Network.loadingFinished", "Network.loadingFailed":
			t.record(received.Method, received.Params)
		case "Page.screencastFrame":
			t.screencastFrame(received.Params)
		case "Fetch.requestPaused":
			go t.paused(received.Session, received.Params)
		case "Target.attachedToTarget":
			go t.frameAttached(received.Params)
		case "Target.detachedFromTarget":
			t.frameDetached(received.Params)
		case "Page.frameNavigated":
			var navigation page.EventFrameNavigated
			if jsonv2.Unmarshal(received.Params, &navigation, chromedp.DefaultUnmarshalOptions) == nil && navigation.Frame != nil && navigation.Frame.ParentID == "" {
				t.mutex.Lock()
				t.world = 0 // a new document: the old isolated world is gone, and its frames
				t.frames = nil
				t.mutex.Unlock()
			}
		}
	}
}

func (t *Tab) setLoading(loading bool) {
	t.mutex.Lock()
	t.loading = loading
	t.mutex.Unlock()
}

// Loading reports a new document on its way that cannot be read yet: a link or a form the page
// followed, whose server has not answered.
func (t *Tab) Loading() bool {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	return t.loading
}

// forget stops routing the session's events to the tab and ends its dispatch goroutine.
func (t *Tab) forget() {
	t.browser.mutex.Lock()
	delete(t.browser.tabs, t.session)

	for session, tab := range t.browser.frames {
		if tab == t {
			delete(t.browser.frames, session)
		}
	}
	t.browser.mutex.Unlock()
	t.events.close()
}

// Pointer is where the mouse was left.
func (t *Tab) Pointer() (float64, float64) { return t.mouseX, t.mouseY }

// SetPointer says where the pointer is, such as where Pointer left it before the tab was attached
// again, so the next path starts there.
func (t *Tab) SetPointer(x, y float64) { t.mouseX, t.mouseY = x, y }

// Dialogs returns the messages of dialogs the page opened since the last call.
func (t *Tab) Dialogs() []string {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	dialogs := t.dialogs
	t.dialogs = nil

	return dialogs
}

// Call sends a command on the tab's session.
func (t *Tab) Call(ctx context.Context, method string, params, result any) error {
	return t.browser.call(ctx, t.session, method, params, result)
}

// Close closes the tab (only this tab; the browser keeps running).
func (t *Tab) Close(ctx context.Context) error {
	t.forget()
	t.browser.opened.drop(t.TargetID)

	return t.browser.Call(ctx, "Target.closeTarget", map[string]any{"targetId": t.TargetID}, nil)
}

// Open loads pageURL and waits only until the document can be read (DOMContentLoaded), or ctx ends,
// which is not an error once the page has committed: ads, trackers and images that hold the load event
// back for many seconds are not waited for. The caller then waits for the page to draw itself (Settle).
func (t *Tab) Open(ctx context.Context, pageURL string) error {
	drain(t.ready)

	var result struct {
		ErrorText string `json:"errorText"`
	}

	address := pageURL
	if rewrite := t.browser.opened.Rewrite; rewrite != nil {
		address = rewrite(pageURL)
	}

	if err := t.Call(ctx, "Page.navigate", map[string]any{"url": address}, &result); err != nil {
		return err
	}

	if result.ErrorText != "" {
		return fmt.Errorf("navigating to %s: %s", pageURL, result.ErrorText)
	}

	select {
	case <-t.ready:
	case <-ctx.Done():
	}

	return nil
}

// signal sets a one-slot event channel; an unread signal is kept, a second one is dropped.
func signal(slot chan struct{}) {
	select {
	case slot <- struct{}{}:
	default:
	}
}

// drain clears a signal left from an earlier document.
func drain(slot chan struct{}) {
	select {
	case <-slot:
	default:
	}
}

func randomName() string {
	randomBytes := make([]byte, 6)
	rand.Read(randomBytes)

	return "w" + hex.EncodeToString(randomBytes)
}

// worldSalt makes world names unguessable; worlds are per tab and stable for this server process, so
// element references kept in the world survive between tool calls, whichever connection makes them. It
// is set once when the process starts and only read after, so it is a per-process constant, not state.
var worldSalt = randomName()

func (t *Tab) worldName() string {
	hash := sha256.Sum256([]byte(worldSalt + string(t.TargetID)))
	return "w" + hex.EncodeToString(hash[:6])
}

// isolatedWorld returns the execution context of the tab's isolated world in the current document
// (Chrome returns the same world for the same name, so its globals persist until the page navigates).
func (t *Tab) isolatedWorld(ctx context.Context) (runtime.ExecutionContextID, error) {
	t.mutex.Lock()
	world := t.world
	t.mutex.Unlock()

	if world != 0 {
		return world, nil
	}

	// A tab's main frame has the tab's id, across every navigation.
	var result page.CreateIsolatedWorldResult
	if err := t.Call(ctx, "Page.createIsolatedWorld", map[string]any{"frameId": cdp.FrameID(t.TargetID), "worldName": t.worldName()}, &result); err != nil {
		return 0, err
	}

	t.mutex.Lock()
	t.world = result.ExecutionContextID
	t.mutex.Unlock()

	return result.ExecutionContextID, nil
}

// Eval evaluates expression in an isolated world (the page's DOM, not its JavaScript globals) and decodes the
// JSON result into out (nil to ignore it). Promises are awaited.
func (t *Tab) Eval(ctx context.Context, expression string, out any) error {
	return evaluate(ctx, t, expression, out)
}

// evaluate is Eval in where; a world the document took with it when it navigated is made again once.
func evaluate(ctx context.Context, where scope, expression string, out any) error {
	for attempt := 0; attempt < 2; attempt++ {
		world, err := where.context(ctx)
		if err != nil {
			return err
		}

		var result runtime.EvaluateResult

		err = where.call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "contextId": world, "returnByValue": true, "awaitPromise": true}, &result)
		if err != nil {
			if attempt == 0 && navigated(err) {
				where.reset() // navigated meanwhile: make a new world
				continue
			}

			return err
		}

		if result.ExceptionDetails != nil {
			return errors.New("script error: " + exceptionText(result.ExceptionDetails))
		}

		if out != nil && result.Result != nil && len(result.Result.Value) > 0 {
			return jsonv2.Unmarshal(result.Result.Value, out, chromedp.DefaultUnmarshalOptions)
		}

		return nil
	}

	return errors.New("the page kept navigating")
}

// SetFiles puts files on the file input that expression (run in the isolated world) evaluates to, as if the
// person picked them in the file dialog.
func (t *Tab) SetFiles(ctx context.Context, expression string, files []string) error {
	return setFiles(ctx, t, expression, files)
}

func setFiles(ctx context.Context, where scope, expression string, files []string) error {
	world, err := where.context(ctx)
	if err != nil {
		return err
	}

	var result runtime.EvaluateResult
	if err := where.call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "contextId": world}, &result); err != nil {
		return err
	}

	if result.ExceptionDetails != nil || result.Result == nil || result.Result.ObjectID == "" {
		return errors.New("file input not found")
	}

	defer where.call(ctx, "Runtime.releaseObject", map[string]any{"objectId": result.Result.ObjectID}, nil)

	return where.call(ctx, "DOM.setFileInputFiles", map[string]any{"files": files, "objectId": result.Result.ObjectID}, nil)
}

// Back goes one step back in the tab's history, as the browser's back button does, and waits for the
// page to settle. It fails when there is no page to go back to.
func (t *Tab) Back(ctx context.Context) error {
	var history struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			ID int `json:"id"`
		} `json:"entries"`
	}
	if err := t.Call(ctx, "Page.getNavigationHistory", nil, &history); err != nil {
		return err
	}

	if history.CurrentIndex < 1 || history.CurrentIndex >= len(history.Entries) {
		return errors.New("there is no page to go back to")
	}

	if err := t.Call(ctx, "Page.navigateToHistoryEntry", map[string]any{"entryId": history.Entries[history.CurrentIndex-1].ID}, nil); err != nil {
		return err
	}

	t.Settle(ctx, 500*time.Millisecond)

	return nil
}
