package cdp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
)

// Frame is the document of a frame in a tab that the tab's own world cannot reach: a frame from another
// origin, run in the tab's process or, from another site, in a process of its own. It is read in an
// isolated world of its own, made the same way as the tab's (the page cannot see it). Input is not the
// frame's: it goes to the tab at the page's coordinates, and Chrome routes it into the frame.
type Frame struct {
	tab     *Tab
	session target.SessionID // the tab's session, or one of the frame's own process
	id      cdp.FrameID

	mutex sync.Mutex
	world runtime.ExecutionContextID // 0 when unknown
}

// scope is where scripts run: the tab's main world or a frame's.
type scope interface {
	call(ctx context.Context, method string, params, result any) error
	context(ctx context.Context) (runtime.ExecutionContextID, error)
	reset()
}

func (t *Tab) call(ctx context.Context, method string, params, result any) error {
	return t.Call(ctx, method, params, result)
}

func (t *Tab) context(ctx context.Context) (runtime.ExecutionContextID, error) {
	return t.isolatedWorld(ctx)
}

func (t *Tab) reset() {
	t.mutex.Lock()
	t.world = 0
	t.mutex.Unlock()
}

func (f *Frame) call(ctx context.Context, method string, params, result any) error {
	return f.tab.browser.call(ctx, f.session, method, params, result)
}

func (f *Frame) context(ctx context.Context) (runtime.ExecutionContextID, error) {
	f.mutex.Lock()
	world := f.world
	f.mutex.Unlock()

	if world != 0 {
		return world, nil
	}

	var result struct {
		ExecutionContextID runtime.ExecutionContextID `json:"executionContextId"`
	}
	if err := f.call(ctx, "Page.createIsolatedWorld", map[string]any{"frameId": f.id, "worldName": f.tab.worldName()}, &result); err != nil {
		return 0, err
	}

	f.mutex.Lock()
	f.world = result.ExecutionContextID
	f.mutex.Unlock()

	return result.ExecutionContextID, nil
}

func (f *Frame) reset() {
	f.mutex.Lock()
	f.world = 0
	f.mutex.Unlock()
}

// Tab is the tab the frame is in: input goes there.
func (f *Frame) Tab() *Tab { return f.tab }

// Eval is Tab.Eval in the frame's document.
func (f *Frame) Eval(ctx context.Context, expression string, out any) error {
	err := evaluate(ctx, f, expression, out)
	if err != nil && strings.Contains(err.Error(), "Session with given id not found") {
		// The frame moved to another process: the next Frame call finds it there.
		f.tab.mutex.Lock()
		if f.tab.frames[f.id] == f {
			delete(f.tab.frames, f.id)
		}
		f.tab.mutex.Unlock()
	}

	return err
}

// SetFiles is Tab.SetFiles for a file input in the frame.
func (f *Frame) SetFiles(ctx context.Context, expression string, files []string) error {
	return setFiles(ctx, f, expression, files)
}

// Frame is the frame of the iframe that expression, run in the tab's world, evaluates to.
func (t *Tab) Frame(ctx context.Context, expression string) (*Frame, error) {
	return t.frameOf(ctx, t, t.session, expression)
}

// Frame is Tab.Frame for an iframe inside this frame.
func (f *Frame) Frame(ctx context.Context, expression string) (*Frame, error) {
	return f.tab.frameOf(ctx, f, f.session, expression)
}

// RevealClosed is Tab.RevealClosed in the frame's document.
func (f *Frame) RevealClosed(ctx context.Context, expression string) (int, error) {
	return revealClosed(ctx, f, expression)
}

// RevealClosed hands the closed shadow roots of the elements that expression, run in the tab's world,
// evaluates to (an array) to the world, and reports how many it handed over: each is kept in window.__bfClosed, a WeakMap from host to root,
// so scripts there read and click inside them as inside open ones. Page scripts cannot reach a closed
// root; the browser's own view of the DOM can, and the page cannot see it looked.
func (t *Tab) RevealClosed(ctx context.Context, expression string) (int, error) {
	return revealClosed(ctx, t, expression)
}

// ErrNoFrame: the element is not a frame showing a document.
var ErrNoFrame = errors.New("not a frame with a page in it")

// frameOf finds the frame of the iframe expression evaluates to in where, whose commands go on session.
// A frame in the same process is reached on that session; one in a process of its own is a target of
// its own, attached once for the tab. Frames are kept for the tab, so a frame's world, and the refs in
// it, outlive the call.
func (t *Tab) frameOf(ctx context.Context, where scope, session target.SessionID, expression string) (*Frame, error) {
	var id cdp.FrameID

	err := withObject(ctx, where, expression, func(objectID runtime.RemoteObjectID) error {
		var described struct {
			Node struct {
				FrameID cdp.FrameID `json:"frameId"`
			} `json:"node"`
		}
		if err := where.call(ctx, "DOM.describeNode", map[string]any{"objectId": objectID}, &described); err != nil {
			return err
		}

		id = described.Node.FrameID

		return nil
	})
	if err != nil {
		return nil, err
	}

	if id == "" {
		return nil, ErrNoFrame
	}

	t.mutex.Lock()
	known := t.frames[id]
	t.mutex.Unlock()

	if known != nil {
		return known, nil
	}

	frame := &Frame{tab: t, session: session, id: id}
	if _, err := frame.context(ctx); err != nil {
		// Not in this process: a frame from another site runs in its own, as a target of its own.
		var attached struct {
			SessionID target.SessionID `json:"sessionId"`
		}
		if attachErr := t.attachFrame(ctx, id, &attached); attachErr != nil {
			return nil, errors.Join(ErrNoFrame, err, attachErr)
		}

		frame.session = attached.SessionID
		if _, err := frame.context(ctx); err != nil {
			t.browser.Call(ctx, "Target.detachFromTarget", map[string]any{"sessionId": attached.SessionID}, nil)
			return nil, err
		}

		t.mutex.Lock()
		t.children = append(t.children, attached.SessionID)
		t.mutex.Unlock()
	}

	t.mutex.Lock()
	if t.frames == nil {
		t.frames = map[cdp.FrameID]*Frame{}
	}

	if known := t.frames[id]; known != nil {
		frame = known
	} else {
		t.frames[id] = frame
	}
	t.mutex.Unlock()

	return frame, nil
}

// attachFrame attaches to the target of frame id. A frame still loading is listed as a target a moment
// before it can be attached, so while it is listed attachFrame tries again, for up to a second.
func (t *Tab) attachFrame(ctx context.Context, id cdp.FrameID, attached any) error {
	for try := 0; ; try++ {
		err := t.browser.Call(ctx, "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, attached)
		if err == nil || try >= 10 || !t.browser.listed(ctx, target.ID(id)) {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// listed reports whether the browser lists target id.
func (b *Browser) listed(ctx context.Context, id target.ID) bool {
	var targets struct {
		TargetInfos []struct {
			TargetID target.ID `json:"targetId"`
		} `json:"targetInfos"`
	}
	if b.Call(ctx, "Target.getTargets", nil, &targets) != nil {
		return false
	}

	for _, info := range targets.TargetInfos {
		if info.TargetID == id {
			return true
		}
	}

	return false
}

// detachFrames drops the sessions of frames in other processes.
func (t *Tab) detachFrames(ctx context.Context) {
	t.mutex.Lock()
	children := t.children
	t.children, t.frames = nil, nil
	t.mutex.Unlock()

	for _, session := range children {
		t.browser.Call(ctx, "Target.detachFromTarget", map[string]any{"sessionId": session}, nil)
	}
}

// group names the objects one call holds, so they are released together.
const group = "bf"

// withObject runs use with the remote object expression evaluates to in where, then releases it.
func withObject(ctx context.Context, where scope, expression string, use func(runtime.RemoteObjectID) error) error {
	for attempt := 0; attempt < 2; attempt++ {
		world, err := where.context(ctx)
		if err != nil {
			return err
		}

		var result runtime.EvaluateResult

		err = where.call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "contextId": world, "objectGroup": group}, &result)
		if err != nil && attempt == 0 && navigated(err) {
			where.reset()
			continue
		}

		if err != nil {
			return err
		}

		defer where.call(ctx, "Runtime.releaseObjectGroup", map[string]any{"objectGroup": group}, nil)

		if result.ExceptionDetails != nil {
			return errors.New("script error: " + exceptionText(result.ExceptionDetails))
		}

		if result.Result == nil || result.Result.ObjectID == "" {
			return ErrNoFrame
		}

		return use(result.Result.ObjectID)
	}

	return errors.New("the page kept navigating")
}

// revealClosed is RevealClosed in where.
func revealClosed(ctx context.Context, where scope, expression string) (int, error) {
	found := 0

	err := withObject(ctx, where, expression, func(list runtime.RemoteObjectID) error {
		var properties struct {
			Result []struct {
				Name  string `json:"name"`
				Value *struct {
					ObjectID runtime.RemoteObjectID `json:"objectId"`
				} `json:"value"`
			} `json:"result"`
		}
		if err := where.call(ctx, "Runtime.getProperties", map[string]any{"objectId": list, "ownProperties": true}, &properties); err != nil {
			return err
		}

		world, err := where.context(ctx)
		if err != nil {
			return err
		}

		for _, property := range properties.Result {
			if property.Value == nil || property.Value.ObjectID == "" || strings.Trim(property.Name, "0123456789") != "" {
				continue
			}

			var described struct {
				Node struct {
					ShadowRoots []struct {
						BackendNodeID  cdp.BackendNodeID `json:"backendNodeId"`
						ShadowRootType string            `json:"shadowRootType"`
					} `json:"shadowRoots"`
				} `json:"node"`
			}
			if err := where.call(ctx, "DOM.describeNode", map[string]any{"objectId": property.Value.ObjectID}, &described); err != nil {
				continue
			}

			for _, root := range described.Node.ShadowRoots {
				if root.ShadowRootType != "closed" {
					continue
				}

				var resolved struct {
					Object struct {
						ObjectID runtime.RemoteObjectID `json:"objectId"`
					} `json:"object"`
				}
				if err := where.call(ctx, "DOM.resolveNode", map[string]any{"backendNodeId": root.BackendNodeID, "executionContextId": world, "objectGroup": group}, &resolved); err != nil {
					continue
				}

				where.call(ctx, "Runtime.callFunctionOn", map[string]any{
					"objectId":            resolved.Object.ObjectID,
					"functionDeclaration": "function () { (window.__bfClosed || (window.__bfClosed = new WeakMap())).set(this.host, this); }",
				}, nil)

				found++
			}
		}

		return nil
	})

	return found, err
}

// exceptionText is the message of a script's exception.
func exceptionText(details *runtime.ExceptionDetails) string {
	if details.Exception != nil && details.Exception.Description != "" {
		return details.Exception.Description
	}

	return details.Text
}
