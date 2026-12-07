package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp/jsonv2"
)

// Waiting is driven by what the page reports, never by polling: a condition is re-checked when the DOM
// changes (a MutationObserver in the isolated world), a scroll is over when the page says scrollend, and
// the network is idle when its request events say nothing is in flight. The only durations are a
// quiet window (how long "nothing changed" must last) and the caller's context deadline.

// waitJS resolves with cond's value once it is truthy, checking it now and after every DOM change. It
// gives up (resolves null) after ms, so an abandoned wait never leaves an observer on the page.
const waitJS = `new Promise(res => {
  const ok = () => { try { return (%s) } catch (e) { return null } };
  const v = ok();
  if (v) return res(v);
  let done = false;
  const finish = x => { if (done) return; done = true; mo.disconnect(); res(x); };
  const mo = new MutationObserver(() => { const x = ok(); if (x) finish(x); });
  mo.observe(document, {subtree: true, childList: true, attributes: true, characterData: true});
  setTimeout(() => finish(null), %d);
})`

// WaitFor waits until cond (a JavaScript expression run in the isolated world) is truthy and decodes its
// value into out (nil to ignore). A navigation in between is followed: the wait starts again on the new
// document once it has loaded. It returns false when ctx ends first.
func (t *Tab) WaitFor(ctx context.Context, cond string, out any) (bool, error) {
	for ctx.Err() == nil {
		var raw json.RawMessage
		err := t.Eval(ctx, fmt.Sprintf(waitJS, cond, remainingMS(ctx)), &raw)
		if err != nil {
			if ctx.Err() != nil {
				return false, nil
			}
			if navigated(err) {
				if !t.awaitLoad(ctx) {
					return false, nil
				}
				continue
			}
			return false, err
		}
		if len(raw) == 0 || string(raw) == "null" || string(raw) == "false" {
			return false, nil // the page-side bound ran out with ctx
		}
		if out != nil {
			return true, json.Unmarshal(raw, out)
		}
		return true, nil
	}
	return false, nil
}

// quietJS resolves once the DOM has gone ms without a change.
const quietJS = `new Promise(res => {
  let t = setTimeout(() => { mo.disconnect(); res(true); }, %d);
  const mo = new MutationObserver(() => { clearTimeout(t); t = setTimeout(() => { mo.disconnect(); res(true); }, %d); });
  mo.observe(document, {subtree: true, childList: true, attributes: true, characterData: true});
})`

// Settle waits after an action for the page to react: when it navigates, until the new page has loaded;
// then until its DOM has gone quiet for quiet. ctx bounds the whole wait.
func (t *Tab) Settle(ctx context.Context, quiet time.Duration) {
	ms := int(quiet / time.Millisecond)
	for try := 0; try < 3 && ctx.Err() == nil; try++ {
		err := t.Eval(ctx, fmt.Sprintf(quietJS, ms, ms), nil)
		if err == nil || !navigated(err) {
			return
		}
		if !t.awaitLoad(ctx) {
			return
		}
	}
}

// scrollJS resolves when a scroll in progress ends (scrollend), or at once when nothing scrolls within
// two frames. A tab in the background draws no frames (Chrome pauses requestAnimationFrame there) and
// does not scroll smoothly, so it resolves at once; scrollMaxMS bounds a scroll that never reports its
// end.
const scrollJS = `new Promise(res => {
  let moving = false, done = false;
  const finish = () => { if (done) return; done = true; removeEventListener('scroll', onScroll, true); removeEventListener('scrollend', finish, true); res(true); };
  const onScroll = () => { moving = true; };
  if (document.visibilityState === 'hidden') return finish();
  addEventListener('scroll', onScroll, true);
  addEventListener('scrollend', finish, true);
  requestAnimationFrame(() => requestAnimationFrame(() => { if (!moving) finish(); }));
  setTimeout(finish, %d);
})`

const scrollMaxMS = 1500

// ScrollEnd waits for a scroll the last wheel turn started to finish (smooth scrolling keeps moving
// after the event).
func (t *Tab) ScrollEnd(ctx context.Context) error {
	err := t.Eval(ctx, fmt.Sprintf(scrollJS, scrollMaxMS), nil)
	if err != nil && navigated(err) {
		return nil
	}
	return err
}

// awaitLoad waits until the new document can be read (DOMContentLoaded or load); false when ctx ends
// first.
func (t *Tab) awaitLoad(ctx context.Context) bool {
	select {
	case <-t.ready:
		return true
	case <-ctx.Done():
		return false
	}
}

// navigated reports an evaluation that failed because the document went away under it.
func navigated(err error) bool {
	s := err.Error()
	return strings.Contains(s, "context") || strings.Contains(s, "navigat") || strings.Contains(s, "Inspected target")
}

// remainingMS is the page-side bound for a wait: what is left of ctx, or a minute without a deadline.
func remainingMS(ctx context.Context) int {
	if d, ok := ctx.Deadline(); ok {
		return max(1, int(time.Until(d)/time.Millisecond))
	}
	return 60_000
}

// Network follows a tab's requests so a caller can wait for the network to go idle. Watch it before
// the navigation or action whose requests should count.
type Network struct {
	quiet    time.Duration
	mu       sync.Mutex
	inflight int
	idle     chan struct{} // closed while idle; replaced when a request starts
	timer    *time.Timer
}

// WatchNetwork enables the Network domain on the tab and tracks requests in flight. The network counts
// as idle once nothing has been in flight for quiet.
func (t *Tab) WatchNetwork(ctx context.Context, quiet time.Duration) (*Network, error) {
	n := &Network{quiet: quiet, idle: make(chan struct{})}
	n.mu.Lock()
	n.arm()
	n.mu.Unlock()
	t.On(func(method string, _ jsonv2.Value) {
		switch method {
		case "Network.requestWillBeSent":
			n.change(+1)
		case "Network.loadingFinished", "Network.loadingFailed":
			n.change(-1)
		}
	})
	if err := t.Call(ctx, "Network.enable", map[string]any{}, nil); err != nil {
		return nil, err
	}
	return n, nil
}

func (n *Network) change(d int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.inflight = max(0, n.inflight+d)
	select {
	case <-n.idle:
		n.idle = make(chan struct{}) // was idle: not any more
	default:
	}
	if n.timer != nil {
		n.timer.Stop()
		n.timer = nil
	}
	if n.inflight == 0 {
		n.arm()
	}
}

// arm starts the quiet window; n.mu is held.
func (n *Network) arm() {
	ch := n.idle
	n.timer = time.AfterFunc(n.quiet, func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.inflight == 0 && n.idle == ch {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
	})
}

// Idle waits until the network is idle; false when ctx ends first.
func (n *Network) Idle(ctx context.Context) bool {
	n.mu.Lock()
	ch := n.idle
	n.mu.Unlock()
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}
