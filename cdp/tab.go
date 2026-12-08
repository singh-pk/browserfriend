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

// Tab is one page target the server opened, on its own flat session.
type Tab struct {
	browser  *Browser
	Session  target.SessionID
	TargetID target.ID
	events   *queue

	mutex    sync.Mutex
	handlers []func(method string, params jsonv2.Value)
	world    runtime.ExecutionContextID // isolated world in the current document, 0 when unknown
	frame    cdp.FrameID
	loaded   chan struct{} // the load event
	ready    chan struct{} // DOMContentLoaded or load, whichever comes first: the document can be read

	mouseX, mouseY float64          // where the pointer was left: the next path starts there
	typing         *humanize.Typist // typing session, see typist

	dialogs []string // dialogs the page opened, answered automatically
}

// NewTab opens a blank tab of its own (in the background when asked) and attaches to it. Only the
// Page domain is enabled (load events and frames); never Runtime. A foreground tab is the visible tab
// of the browser's current window but does not raise the window or take the person's focus.
func (b *Browser) NewTab(ctx context.Context, background bool) (*Tab, error) {
	params := map[string]any{"url": "about:blank", "background": background}
	if !background {
		params["focus"] = false
	}

	return b.create(ctx, params, !background)
}

// NewWindow opens a blank tab in a window of its own and attaches to it, without raising the window or
// taking the person's focus. Parallel work uses one window per worker: a window's active tab takes input
// even while another window is in front (the browser is launched so covered windows are not treated as
// hidden), where a background tab would not.
func (b *Browser) NewWindow(ctx context.Context) (*Tab, error) {
	return b.create(ctx, map[string]any{"url": "about:blank", "newWindow": true, "focus": false}, true)
}

// NewPage opens a tab to work in: in the browser's current window when the server is working in no other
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
	var result struct {
		TargetInfos []Target `json:"targetInfos"`
	}
	if err := b.Call(ctx, "Target.getTargets", map[string]any{}, &result); err != nil {
		return nil, err
	}

	return result.TargetInfos, nil
}

// working reports whether a tab the server opened to work in is still open (tabs closed by the person
// are forgotten). When the browser cannot say, it answers true, so the caller keeps to its own window.
func (b *Browser) working(ctx context.Context) bool {
	targets, err := b.Targets(ctx)
	if err != nil {
		return true
	}

	alive := map[target.ID]bool{}
	for _, listed := range targets {
		alive[listed.ID] = true
	}

	return b.opened.busy(b.address, alive)
}

func (b *Browser) create(ctx context.Context, params map[string]any, work bool) (*Tab, error) {
	var created struct {
		TargetID target.ID `json:"targetId"`
	}
	if err := b.Call(ctx, "Target.createTarget", params, &created); err != nil {
		return nil, err
	}

	b.opened.add(b.address, created.TargetID, false)

	tab, err := b.Attach(ctx, created.TargetID)
	if err != nil {
		b.opened.drop(created.TargetID)
		b.Call(ctx, "Target.closeTarget", map[string]any{"targetId": created.TargetID}, nil)

		return nil, err
	}

	if work {
		b.opened.add(b.address, created.TargetID, true)
	}

	return tab, nil
}

// Attach attaches to a page target that is already open (such as a tab the server opened in an earlier
// call), with the same rules as NewTab.
func (b *Browser) Attach(ctx context.Context, id target.ID) (*Tab, error) {
	var attached struct {
		SessionID target.SessionID `json:"sessionId"`
	}
	if err := b.Call(ctx, "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, &attached); err != nil {
		return nil, err
	}

	tab := &Tab{browser: b, Session: attached.SessionID, TargetID: id, events: newQueue(), loaded: make(chan struct{}, 1), ready: make(chan struct{}, 1), mouseX: 200, mouseY: 200}
	b.mutex.Lock()
	b.tabs[attached.SessionID] = tab
	b.mutex.Unlock()

	go tab.dispatch()

	if err := tab.Call(ctx, "Page.enable", nil, nil); err != nil {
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
	t.forget()
	return t.browser.Call(ctx, "Target.detachFromTarget", map[string]any{"sessionId": t.Session}, nil)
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
// now (clearing a check), never for the server's own work.
func (t *Tab) Front(ctx context.Context) error {
	t.unminimize(ctx)
	return t.Call(ctx, "Page.bringToFront", nil, nil)
}

// unminimize restores the tab's window in place when it is minimised; errors are ignored, as the
// caller's next step reports a window that still takes no input.
func (t *Tab) unminimize(ctx context.Context) {
	var window struct {
		WindowID int64 `json:"windowId"`
		Bounds   struct {
			WindowState string `json:"windowState"`
		} `json:"bounds"`
	}
	if err := t.browser.Call(ctx, "Browser.getWindowForTarget", map[string]any{"targetId": t.TargetID}, &window); err == nil && window.Bounds.WindowState == "minimized" {
		t.browser.Call(ctx, "Browser.setWindowBounds", map[string]any{"windowId": window.WindowID, "bounds": map[string]any{"windowState": "normal"}}, nil)
	}
}

func (t *Tab) dispatch() {
	for {
		received, ok := t.events.pop()
		if !ok {
			return
		}

		switch received.Method {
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
			var dialog struct {
				Message string `json:"message"`
				Type    string `json:"type"`
			}
			Decode(received.Params, &dialog)
			t.mutex.Lock()
			t.dialogs = append(t.dialogs, dialog.Type+": "+dialog.Message)
			t.mutex.Unlock()

			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				t.Call(ctx, "Page.handleJavaScriptDialog", map[string]any{"accept": dialog.Type == "alert"}, nil)
			}()
		case "Page.frameNavigated":
			var navigation page.EventFrameNavigated
			if jsonv2.Unmarshal(received.Params, &navigation, chromedp.DefaultUnmarshalOptions) == nil && navigation.Frame != nil && navigation.Frame.ParentID == "" {
				t.mutex.Lock()
				t.world, t.frame = 0, navigation.Frame.ID // a new document: the old isolated world is gone
				t.mutex.Unlock()
			}
		}

		t.mutex.Lock()
		handlers := append([]func(string, jsonv2.Value){}, t.handlers...)
		t.mutex.Unlock()

		for _, handler := range handlers {
			handler(received.Method, received.Params)
		}
	}
}

// forget stops routing the session's events to the tab and ends its dispatch goroutine.
func (t *Tab) forget() {
	t.browser.mutex.Lock()
	delete(t.browser.tabs, t.Session)
	t.browser.mutex.Unlock()
	t.events.close()
}

// Pointer is where the mouse was left.
func (t *Tab) Pointer() (float64, float64) { return t.mouseX, t.mouseY }

// Dialogs returns the messages of dialogs the page opened since the last call.
func (t *Tab) Dialogs() []string {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	dialogs := t.dialogs
	t.dialogs = nil

	return dialogs
}

// On adds an event handler. Handlers run one at a time on the tab's event goroutine; one that needs to
// call the browser must do so in its own goroutine.
func (t *Tab) On(handler func(method string, params jsonv2.Value)) {
	t.mutex.Lock()
	t.handlers = append(t.handlers, handler)
	t.mutex.Unlock()
}

// Decode unmarshals event params.
func Decode(params jsonv2.Value, value any) error {
	return jsonv2.Unmarshal(params, value, chromedp.DefaultUnmarshalOptions)
}

// Call sends a command on the tab's session.
func (t *Tab) Call(ctx context.Context, method string, params, result any) error {
	return t.browser.call(ctx, t.Session, method, params, result)
}

// Close closes the tab (only this tab; the browser keeps running).
func (t *Tab) Close(ctx context.Context) error {
	t.forget()
	t.browser.opened.drop(t.TargetID)

	return t.browser.Call(ctx, "Target.closeTarget", map[string]any{"targetId": t.TargetID}, nil)
}

// Navigate loads pageURL and waits for the load event (or ctx to end, which is not an error once the page
// has committed: slow third-party resources should not fail a read).
func (t *Tab) Navigate(ctx context.Context, pageURL string) error {
	return t.navigate(ctx, pageURL, t.loaded)
}

// Open loads pageURL and waits only until the document can be read (DOMContentLoaded): ads, trackers and
// images that hold the load event back for many seconds are not waited for. The caller then waits for
// the page to draw itself (Settle).
func (t *Tab) Open(ctx context.Context, pageURL string) error {
	return t.navigate(ctx, pageURL, t.ready)
}

func (t *Tab) navigate(ctx context.Context, pageURL string, until chan struct{}) error {
	pageURL = t.browser.opened.url(pageURL) // from the dev sandbox while it is on
	drain(t.loaded)
	drain(t.ready)

	var result struct {
		FrameID   cdp.FrameID `json:"frameId"`
		ErrorText string      `json:"errorText"`
	}
	if err := t.Call(ctx, "Page.navigate", map[string]any{"url": pageURL}, &result); err != nil {
		return err
	}

	if result.ErrorText != "" {
		return fmt.Errorf("navigating to %s: %s", pageURL, result.ErrorText)
	}

	t.mutex.Lock()
	t.frame = result.FrameID
	t.mutex.Unlock()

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

func (t *Tab) mainFrame(ctx context.Context) (cdp.FrameID, error) {
	t.mutex.Lock()
	frame := t.frame
	t.mutex.Unlock()

	if frame != "" {
		return frame, nil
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

	t.mutex.Lock()
	t.frame = tree.FrameTree.Frame.ID
	t.mutex.Unlock()

	return tree.FrameTree.Frame.ID, nil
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

	frame, err := t.mainFrame(ctx)
	if err != nil {
		return 0, err
	}

	var result page.CreateIsolatedWorldResult
	if err := t.Call(ctx, "Page.createIsolatedWorld", map[string]any{"frameId": frame, "worldName": t.worldName()}, &result); err != nil {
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
	for attempt := 0; attempt < 2; attempt++ {
		world, err := t.isolatedWorld(ctx)
		if err != nil {
			return err
		}

		var result runtime.EvaluateResult

		err = t.Call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "contextId": world, "returnByValue": true, "awaitPromise": true}, &result)
		if err != nil {
			if attempt == 0 && strings.Contains(err.Error(), "context") {
				t.mutex.Lock()
				t.world, t.frame = 0, "" // navigated meanwhile: make a new world
				t.mutex.Unlock()

				continue
			}

			return err
		}

		if result.ExceptionDetails != nil {
			message := result.ExceptionDetails.Text
			if result.ExceptionDetails.Exception != nil && result.ExceptionDetails.Exception.Description != "" {
				message = result.ExceptionDetails.Exception.Description
			}

			return errors.New("script error: " + message)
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
	world, err := t.isolatedWorld(ctx)
	if err != nil {
		return err
	}

	var result runtime.EvaluateResult
	if err := t.Call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "contextId": world}, &result); err != nil {
		return err
	}

	if result.ExceptionDetails != nil || result.Result == nil || result.Result.ObjectID == "" {
		return errors.New("file input not found")
	}

	defer t.Call(ctx, "Runtime.releaseObject", map[string]any{"objectId": result.Result.ObjectID}, nil)

	return t.Call(ctx, "DOM.setFileInputFiles", map[string]any{"files": files, "objectId": result.Result.ObjectID}, nil)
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
