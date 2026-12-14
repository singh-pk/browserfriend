package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Waiting is driven by what the page reports, never by polling: a condition is re-checked when the DOM
// changes (a MutationObserver in the isolated world) or the document's readyState does, a scroll is over when the page says scrollend, and
// the network is idle when its request events say nothing is in flight. The only durations are a
// quiet window (how long "nothing changed" must last) and the caller's context deadline.

// waitJS resolves with condition's value once it is truthy, checking it now and after every DOM or
// readyState change. It gives up (resolves null) after ms, so an abandoned wait never leaves an observer
// on the page.
const waitJS = `new Promise(res => {
  const ok = () => { try { return (%s) } catch (e) { return null } };
  const v = ok();
  if (v) return res(v);
  let done = false;
  const finish = x => { if (done) return; done = true; mo.disconnect(); document.removeEventListener('readystatechange', check); res(x); };
  const check = () => { const x = ok(); if (x) finish(x); };
  const mo = new MutationObserver(check);
  mo.observe(document, {subtree: true, childList: true, attributes: true, characterData: true});
  document.addEventListener('readystatechange', check);
  setTimeout(() => finish(null), %d);
})`

// WaitFor waits until condition (a JavaScript expression run in the isolated world) is truthy. A
// navigation in between is followed: the wait starts again on the new document once it can be read. It
// returns false when ctx ends first.
func (t *Tab) WaitFor(ctx context.Context, condition string) (bool, error) {
	for ctx.Err() == nil {
		var raw json.RawMessage

		err := t.Eval(ctx, fmt.Sprintf(waitJS, condition, remainingMS(ctx)), &raw)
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

		return true, nil
	}

	return false, nil
}

// quietJS resolves true once the DOM has gone ms without a change, or false when it is still changing
// after a cap (an animation, a live counter or a ticker may never stop).
const quietJS = `new Promise(res => {
  const finish = quiet => { clearTimeout(t); clearTimeout(cap); mo.disconnect(); res(quiet); };
  let t = setTimeout(() => finish(true), %d);
  const cap = setTimeout(() => finish(false), %d);
  const mo = new MutationObserver(() => { clearTimeout(t); t = setTimeout(() => finish(true), %d); });
  mo.observe(document, {subtree: true, childList: true, attributes: true, characterData: true});
})`

// SettleCap is how long Settle waits for a page to go quiet before it goes on anyway.
const SettleCap = 3 * time.Second

// Settle waits after an action for the page to react: when it navigates, until the new page can be read;
// then until its DOM has gone quiet for quiet, or SettleCap has passed. ctx bounds the whole wait. It
// returns true when the page was still changing at the cap.
func (t *Tab) Settle(ctx context.Context, quiet time.Duration) bool {
	milliseconds := int(quiet / time.Millisecond)

	for try := 0; try < 3 && ctx.Err() == nil; try++ {
		var quieted json.RawMessage

		err := t.Eval(ctx, fmt.Sprintf(quietJS, milliseconds, int(SettleCap/time.Millisecond), milliseconds), &quieted)
		// The old page can sit quiet while the next one's server takes its time: wait for that one.
		if (err == nil && !t.Loading()) || (err != nil && !navigated(err)) {
			return err == nil && string(quieted) == "false"
		}

		if !t.awaitLoad(ctx) {
			return false
		}
	}

	return false
}

// scrollJS resolves when a scroll in progress ends (scrollend), or at once when nothing scrolls within
// two frames. A tab in the background draws no frames (Chrome pauses requestAnimationFrame there) and
// does not scroll smoothly, so it resolves at once; 1.5 s bounds a scroll that never reports its end.
const scrollJS = `new Promise(res => {
  let moving = false, done = false;
  const finish = () => { if (done) return; done = true; removeEventListener('scroll', onScroll, true); removeEventListener('scrollend', finish, true); res(true); };
  const onScroll = () => { moving = true; };
  if (document.visibilityState === 'hidden') return finish();
  addEventListener('scroll', onScroll, true);
  addEventListener('scrollend', finish, true);
  requestAnimationFrame(() => requestAnimationFrame(() => { if (!moving) finish(); }));
  setTimeout(finish, 1500);
})`

// ScrollEnd waits for a scroll the last wheel turn started to finish (smooth scrolling keeps moving
// after the event).
func (t *Tab) ScrollEnd(ctx context.Context) error {
	err := t.Eval(ctx, scrollJS, nil)
	if err != nil && navigated(err) {
		return nil
	}

	return err
}

// awaitLoad waits until the new document can be read (DOMContentLoaded); false when ctx ends first.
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
	message := err.Error()
	return strings.Contains(message, "context") || strings.Contains(message, "navigat") || strings.Contains(message, "Inspected target")
}

// remainingMS is the page-side bound for a wait: what is left of ctx, or a minute without a deadline.
func remainingMS(ctx context.Context) int {
	if deadline, ok := ctx.Deadline(); ok {
		return max(1, int(time.Until(deadline)/time.Millisecond))
	}

	return 60_000
}
