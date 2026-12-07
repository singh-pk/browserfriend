package cdp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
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

// Tab is one page target the engine opened, on its own flat session.
type Tab struct {
	b        *Browser
	Session  target.SessionID
	TargetID target.ID
	events   *queue

	mu       sync.Mutex
	handlers []func(method string, params jsonv2.Value)
	world    runtime.ExecutionContextID // isolated world in the current document, 0 when unknown
	frame    cdp.FrameID
	loaded   chan struct{} // the load event
	ready    chan struct{} // DOMContentLoaded or load, whichever comes first: the document can be read

	mouseX, mouseY float64          // where the pointer was left: the next path starts there
	typing         *humanize.Typist // typing session, see typist

	dialogs []string // dialogs the page opened, answered automatically

	counted bool // this session counts as attached in the browser's Tabs (see Tabs.detach)
}

// NewTab opens a blank tab of its own (in the background when asked) and attaches to it. Only the
// Page domain is enabled (load events and frames); never Runtime. A foreground tab is the visible tab
// of the browser's current window but does not raise the window or take the person's focus.
func (b *Browser) NewTab(ctx context.Context, background bool) (*Tab, error) {
	p := map[string]any{"url": "about:blank", "background": background}
	if !background {
		p["focus"] = false
	}
	return b.create(ctx, p, !background)
}

// NewWindow opens a blank tab in a window of its own and attaches to it, without raising the window or
// taking the person's focus. Parallel work uses one window per worker: a window's active tab takes input
// even while another window is in front (the browser is launched so covered windows are not treated as
// hidden), where a background tab would not.
func (b *Browser) NewWindow(ctx context.Context) (*Tab, error) {
	return b.create(ctx, map[string]any{"url": "about:blank", "newWindow": true, "focus": false}, true)
}

// NewPage opens a tab to work in: in the browser's current window when the engine is working in no other
// tab, else in a window of its own. Chrome cannot say which window a new tab joins (the last active), and
// a tab covered by another takes no input, so a second page in use never shares a window.
func (b *Browser) NewPage(ctx context.Context) (*Tab, error) {
	if b.working(ctx) {
		return b.NewWindow(ctx)
	}
	return b.NewTab(ctx, false)
}

// Target is one of the browser's targets: a page tab, a worker, an extension's page and so on.
type Target struct {
	ID   target.ID `json:"targetId"`
	Type string    `json:"type"` // "page" for a tab
	URL  string    `json:"url"`
}

// Targets lists the browser's targets.
func (b *Browser) Targets(ctx context.Context) ([]Target, error) {
	var r struct {
		TargetInfos []Target `json:"targetInfos"`
	}
	if err := b.Call(ctx, "Target.getTargets", map[string]any{}, &r); err != nil {
		return nil, err
	}
	return r.TargetInfos, nil
}

// Pages lists the browser's page tabs (id -> URL).
func (b *Browser) Pages(ctx context.Context) (map[string]string, error) {
	ts, err := b.Targets(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, t := range ts {
		if t.Type == "page" {
			out[string(t.ID)] = t.URL
		}
	}
	return out, nil
}

// working reports whether a tab the engine opened to work in is still open (tabs closed by the person
// are forgotten). When the browser cannot say, it answers true, so the caller keeps to its own window.
func (b *Browser) working(ctx context.Context) bool {
	ts, err := b.Targets(ctx)
	if err != nil {
		return true
	}
	alive := map[target.ID]bool{}
	for _, t := range ts {
		alive[t.ID] = true
	}
	return b.opened.busy(b.ws, alive)
}

func (b *Browser) create(ctx context.Context, params map[string]any, work bool) (*Tab, error) {
	var created struct {
		TargetID target.ID `json:"targetId"`
	}
	if err := b.Call(ctx, "Target.createTarget", params, &created); err != nil {
		return nil, err
	}
	b.opened.add(b.ws, created.TargetID, false)
	t, err := b.Attach(ctx, created.TargetID)
	if err != nil {
		b.opened.drop(created.TargetID)
		b.Call(ctx, "Target.closeTarget", map[string]any{"targetId": created.TargetID}, nil)
		return nil, err
	}
	if work {
		b.opened.add(b.ws, created.TargetID, true)
	}
	return t, nil
}

// Attach attaches to a page target that is already open (such as a tab the engine opened in an earlier
// call), with the same rules as NewTab.
func (b *Browser) Attach(ctx context.Context, id target.ID) (*Tab, error) {
	var att struct {
		SessionID target.SessionID `json:"sessionId"`
	}
	if err := b.Call(ctx, "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, &att); err != nil {
		return nil, err
	}
	t := &Tab{b: b, Session: att.SessionID, TargetID: id, events: newQueue(), loaded: make(chan struct{}, 1), ready: make(chan struct{}, 1), mouseX: 200, mouseY: 200,
		counted: b.opened.attach(id)}
	b.mu.Lock()
	b.tabs[att.SessionID] = t
	b.mu.Unlock()
	go t.dispatch()
	if err := t.Call(ctx, "Page.enable", nil, nil); err != nil {
		t.Detach(ctx)
		return nil, err
	}
	// Tabs open without taking the person's focus, and Chrome holds keys, clicks and scrolls for a page
	// that is not focused. This makes the page act focused, as it would with its window in front. It
	// lasts only as long as this session, so every attach sets it.
	if err := t.Call(ctx, "Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}, nil); err != nil {
		t.Detach(ctx)
		return nil, err
	}
	return t, nil
}

// Detach drops the session and leaves the tab open.
func (t *Tab) Detach(ctx context.Context) error {
	t.forget()
	return t.b.Call(ctx, "Target.detachFromTarget", map[string]any{"sessionId": t.Session}, nil)
}

// Show makes the tab render, so it takes input, without taking the person's focus: a minimised window
// is restored in place. A tab hidden behind another tab of its window stays hidden (bringing it forward
// would raise its window over the person's work), and Show reports ErrHidden.
func (t *Tab) Show(ctx context.Context) error {
	t.unminimize(ctx)
	var state string
	if err := t.Eval(ctx, `document.visibilityState`, &state); err != nil {
		return err
	}
	if state != "visible" {
		return ErrHidden
	}
	return nil
}

// Front brings the tab and its window to the front for the person: only for a step they asked to do
// now (clearing a check), never for the engine's own work.
func (t *Tab) Front(ctx context.Context) error {
	t.unminimize(ctx)
	return t.Call(ctx, "Page.bringToFront", nil, nil)
}

// unminimize restores the tab's window in place when it is minimised; errors are ignored, as the
// caller's next step reports a window that still takes no input.
func (t *Tab) unminimize(ctx context.Context) {
	var w struct {
		WindowID int64 `json:"windowId"`
		Bounds   struct {
			WindowState string `json:"windowState"`
		} `json:"bounds"`
	}
	if err := t.b.Call(ctx, "Browser.getWindowForTarget", map[string]any{"targetId": t.TargetID}, &w); err == nil && w.Bounds.WindowState == "minimized" {
		t.b.Call(ctx, "Browser.setWindowBounds", map[string]any{"windowId": w.WindowID, "bounds": map[string]any{"windowState": "normal"}}, nil)
	}
}

func (t *Tab) dispatch() {
	for {
		e, ok := t.events.pop()
		if !ok {
			return
		}
		switch e.Method {
		case "Page.loadEventFired":
			select {
			case t.loaded <- struct{}{}:
			default:
			}
			signal(t.ready)
		case "Page.domContentEventFired":
			signal(t.ready)
		case "Page.javascriptDialogOpening":
			// A dialog blocks the page until answered. Alerts are acknowledged; confirm, prompt and
			// "leave site?" are declined, so nothing is agreed to on the person's behalf.
			var d struct {
				Message string `json:"message"`
				Type    string `json:"type"`
			}
			Decode(e.Params, &d)
			t.mu.Lock()
			t.dialogs = append(t.dialogs, d.Type+": "+d.Message)
			t.mu.Unlock()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				t.Call(ctx, "Page.handleJavaScriptDialog", map[string]any{"accept": d.Type == "alert"}, nil)
			}()
		case "Page.frameNavigated":
			var fn page.EventFrameNavigated
			if jsonv2.Unmarshal(e.Params, &fn, chromedp.DefaultUnmarshalOptions) == nil && fn.Frame != nil && fn.Frame.ParentID == "" {
				t.mu.Lock()
				t.world, t.frame = 0, fn.Frame.ID // a new document: the old isolated world is gone
				t.mu.Unlock()
			}
		}
		t.mu.Lock()
		hs := append([]func(string, jsonv2.Value){}, t.handlers...)
		t.mu.Unlock()
		for _, h := range hs {
			h(e.Method, e.Params)
		}
	}
}

// forget stops routing the session's events to the tab and ends its dispatch goroutine.
func (t *Tab) forget() {
	t.b.mu.Lock()
	delete(t.b.tabs, t.Session)
	counted := t.counted
	t.counted = false
	t.b.mu.Unlock()
	if counted {
		t.b.opened.detach(t.TargetID)
	}
	t.events.close()
}

// Pointer is where the mouse was left.
func (t *Tab) Pointer() (float64, float64) { return t.mouseX, t.mouseY }

// SetPointer restores the pointer position on a tab attached again, so the next path starts there.
func (t *Tab) SetPointer(x, y float64) { t.mouseX, t.mouseY = x, y }

// Dialogs returns the messages of dialogs the page opened since the last call.
func (t *Tab) Dialogs() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := t.dialogs
	t.dialogs = nil
	return d
}

// On adds an event handler. Handlers run one at a time on the tab's event goroutine; one that needs to
// call the browser must do so in its own goroutine.
func (t *Tab) On(fn func(method string, params jsonv2.Value)) {
	t.mu.Lock()
	t.handlers = append(t.handlers, fn)
	t.mu.Unlock()
}

// Decode unmarshals event params.
func Decode(params jsonv2.Value, v any) error {
	return jsonv2.Unmarshal(params, v, chromedp.DefaultUnmarshalOptions)
}

// Call sends a command on the tab's session.
func (t *Tab) Call(ctx context.Context, method string, params, res any) error {
	return t.b.call(ctx, t.Session, method, params, res)
}

// Close closes the tab (only this tab; the browser keeps running).
func (t *Tab) Close(ctx context.Context) error {
	t.forget()
	t.b.opened.drop(t.TargetID)
	return t.b.Call(ctx, "Target.closeTarget", map[string]any{"targetId": t.TargetID}, nil)
}

// Navigate loads u and waits for the load event (or ctx to end, which is not an error once the page
// has committed: slow third-party resources should not fail a read).
func (t *Tab) Navigate(ctx context.Context, u string) error { return t.navigate(ctx, u, t.loaded) }

// Open loads u and waits only until the document can be read (DOMContentLoaded): ads, trackers and
// images that hold the load event back for many seconds are not waited for. The caller then waits for
// the page to draw itself (Settle).
func (t *Tab) Open(ctx context.Context, u string) error { return t.navigate(ctx, u, t.ready) }

func (t *Tab) navigate(ctx context.Context, u string, until chan struct{}) error {
	u = t.b.opened.url(u) // from the dev sandbox while it is on
	drain(t.loaded)
	drain(t.ready)
	var res struct {
		FrameID   cdp.FrameID `json:"frameId"`
		ErrorText string      `json:"errorText"`
	}
	if err := t.Call(ctx, "Page.navigate", map[string]any{"url": u}, &res); err != nil {
		return err
	}
	if res.ErrorText != "" {
		return fmt.Errorf("navigating to %s: %s", u, res.ErrorText)
	}
	t.mu.Lock()
	t.frame = res.FrameID
	t.mu.Unlock()
	select {
	case <-until:
	case <-ctx.Done():
	}
	if until == t.loaded {
		drain(t.ready) // this document's DOMContentLoaded: not a signal for the next navigation
	}
	return nil
}

// signal sets a one-slot event channel; an unread signal is kept, a second one is dropped.
func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// drain clears a signal left from an earlier document.
func drain(ch chan struct{}) {
	select {
	case <-ch:
	default:
	}
}

func (t *Tab) mainFrame(ctx context.Context) (cdp.FrameID, error) {
	t.mu.Lock()
	f := t.frame
	t.mu.Unlock()
	if f != "" {
		return f, nil
	}
	var tree struct {
		FrameTree struct {
			Frame struct {
				ID cdp.FrameID `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if err := t.Call(ctx, "Page.getFrameTree", nil, &tree); err != nil {
		return "", err
	}
	t.mu.Lock()
	t.frame = tree.FrameTree.Frame.ID
	t.mu.Unlock()
	return tree.FrameTree.Frame.ID, nil
}

func randomName() string {
	b := make([]byte, 6)
	rand.Read(b)
	return "w" + hex.EncodeToString(b)
}

// worldSalt makes world names unguessable; worlds are per tab and stable for this engine process, so
// element references kept in the world survive between tool calls, whichever connection makes them. It
// is set once when the process starts and only read after, so it is a per-process constant, not state.
var worldSalt = randomName()

func (t *Tab) worldName() string {
	h := sha256.Sum256([]byte(worldSalt + string(t.TargetID)))
	return "w" + hex.EncodeToString(h[:6])
}

// isolatedWorld returns the execution context of the tab's isolated world in the current document
// (Chrome returns the same world for the same name, so its globals persist until the page navigates).
func (t *Tab) isolatedWorld(ctx context.Context) (runtime.ExecutionContextID, error) {
	t.mu.Lock()
	w := t.world
	t.mu.Unlock()
	if w != 0 {
		return w, nil
	}
	f, err := t.mainFrame(ctx)
	if err != nil {
		return 0, err
	}
	var res page.CreateIsolatedWorldResult
	if err := t.Call(ctx, "Page.createIsolatedWorld", map[string]any{"frameId": f, "worldName": t.worldName()}, &res); err != nil {
		return 0, err
	}
	t.mu.Lock()
	t.world = res.ExecutionContextID
	t.mu.Unlock()
	return res.ExecutionContextID, nil
}

// Eval evaluates expr in an isolated world (the page's DOM, not its JavaScript globals) and decodes the
// JSON result into out (nil to ignore it). Promises are awaited.
func (t *Tab) Eval(ctx context.Context, expr string, out any) error {
	for attempt := 0; attempt < 2; attempt++ {
		w, err := t.isolatedWorld(ctx)
		if err != nil {
			return err
		}
		var res runtime.EvaluateResult
		err = t.Call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "contextId": w, "returnByValue": true, "awaitPromise": true}, &res)
		if err != nil {
			if attempt == 0 && strings.Contains(err.Error(), "context") {
				t.mu.Lock()
				t.world, t.frame = 0, "" // navigated meanwhile: make a new world
				t.mu.Unlock()
				continue
			}
			return err
		}
		if res.ExceptionDetails != nil {
			msg := res.ExceptionDetails.Text
			if res.ExceptionDetails.Exception != nil && res.ExceptionDetails.Exception.Description != "" {
				msg = res.ExceptionDetails.Exception.Description
			}
			return errors.New("script error: " + msg)
		}
		if out != nil && res.Result != nil && len(res.Result.Value) > 0 {
			return jsonv2.Unmarshal(res.Result.Value, out, chromedp.DefaultUnmarshalOptions)
		}
		return nil
	}
	return errors.New("the page kept navigating")
}

// SetFiles puts files on the file input that expr (run in the isolated world) evaluates to, as if the
// person picked them in the file dialog.
func (t *Tab) SetFiles(ctx context.Context, expr string, files []string) error {
	w, err := t.isolatedWorld(ctx)
	if err != nil {
		return err
	}
	var res runtime.EvaluateResult
	if err := t.Call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "contextId": w}, &res); err != nil {
		return err
	}
	if res.ExceptionDetails != nil || res.Result == nil || res.Result.ObjectID == "" {
		return errors.New("file input not found")
	}
	defer t.Call(ctx, "Runtime.releaseObject", map[string]any{"objectId": res.Result.ObjectID}, nil)
	return t.Call(ctx, "DOM.setFileInputFiles", map[string]any{"files": files, "objectId": res.Result.ObjectID}, nil)
}

// ErrTabGone: the tab asked for by id no longer exists.
var ErrTabGone = errors.New("is gone (closed?)")

// Tab attaches to tabID, or opens a new page when tabID is empty.
func (b *Browser) Tab(ctx context.Context, tabID string) (*Tab, error) {
	if tabID == "" {
		return b.NewPage(ctx)
	}
	tab, err := b.Attach(ctx, target.ID(tabID))
	if err != nil {
		return nil, fmt.Errorf("tab %s %w", tabID, ErrTabGone)
	}
	return tab, nil
}

// Back goes one step back in the tab's history, as the browser's back button does, and waits for the
// page to settle. It fails when there is no page to go back to.
func (t *Tab) Back(ctx context.Context) error {
	var hist struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			ID int `json:"id"`
		} `json:"entries"`
	}
	if err := t.Call(ctx, "Page.getNavigationHistory", nil, &hist); err != nil {
		return err
	}
	if hist.CurrentIndex < 1 || hist.CurrentIndex >= len(hist.Entries) {
		return errors.New("there is no page to go back to")
	}
	if err := t.Call(ctx, "Page.navigateToHistoryEntry", map[string]any{"entryId": hist.Entries[hist.CurrentIndex-1].ID}, nil); err != nil {
		return err
	}
	t.Settle(ctx, 500*time.Millisecond)
	return nil
}
