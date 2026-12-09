// Package page drives a page in a tab like a person: the mouse wheel brings an element into view and
// clear of overlays, and a click lands on a point inside it, a little off centre, as a hand would. Drags
// work the same way. Elements are found by snapshot ref or by CSS selector. It works on the leak-free
// connection in package cdp: scripts run only in an isolated world.
package page

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"

	"github.com/singh-pk/browserfriend/cdp"
)

// lib is the helper library every script starts with. It runs in the isolated world, so the page cannot
// see it; the element last measured is kept in the world's own globals between calls.
const lib = `const pageTools = window.__bfPage || (window.__bfPage = {
  // ref: an element's ref, the same for as long as the document lives; element: the element of a ref.
  ref(element) { const refs = window.__bfRefs || (window.__bfRefs = { all: [], ids: new WeakMap() }); let id = refs.ids.get(element);
    if (id === undefined) { id = refs.all.push(new WeakRef(element)); refs.ids.set(element, id); } return 'e' + id; },
  element(ref) { const element = window.__bfRefs?.all[+String(ref).slice(1) - 1]?.deref(); return element && element.isConnected ? element : null; },
  // target: the box of element, kept as the target hit() checks; refRect and cssRect measure with it.
  // It ends with a point over the frame element is in, when it is in one and that frame shows: the wheel
  // scrolls only what is under the mouse.
  target(element) { if (!element) return null; window.__bfTarget = element; const rect = element.getBoundingClientRect(), [x, y] = this.offset(element), box = [rect.left + x, rect.top + y, rect.width, rect.height, innerWidth, innerHeight],
    frame = element.ownerDocument.defaultView.frameElement; if (!frame) return box; const outer = frame.getBoundingClientRect(), [frameX, frameY] = this.offset(frame),
    left = Math.max(0, outer.left + frameX), top = Math.max(0, outer.top + frameY), right = Math.min(innerWidth, outer.right + frameX), bottom = Math.min(innerHeight, outer.bottom + frameY);
    return right > left && bottom > top ? [...box, (left + right) / 2, (top + bottom) / 2] : box; },
  // offset: how far the corner of the frame element is in sits from the page's (0, 0 outside frames),
  // through each same-origin frame around it.
  offset(element) { let x = 0, y = 0, frame = element.ownerDocument.defaultView.frameElement; while (frame) { const rect = frame.getBoundingClientRect(), style = frame.ownerDocument.defaultView.getComputedStyle(frame);
    x += rect.left + frame.clientLeft + parseFloat(style.paddingLeft); y += rect.top + frame.clientTop + parseFloat(style.paddingTop); frame = frame.ownerDocument.defaultView.frameElement; } return [x, y]; },
  refRect(ref) { return this.target(this.element(ref)); },
  // cssRect: the nth visible element matching css (and match, a function of an element, when given).
  cssRect(css, nth, match) { return this.target([...document.querySelectorAll(css)].filter(element => element.checkVisibility({ visibilityProperty: true }) && (!match || match(element)))[nth]); },
  // thumb: where the handle of a range input is now (a press elsewhere on its track would jump it);
  // null for anything else.
  thumb(ref) { const element = this.element(ref); if (!element || element.type !== 'range') return null; const rect = element.getBoundingClientRect(), [x, y] = this.offset(element),
    low = element.min === '' ? 0 : +element.min, high = element.max === '' ? 100 : +element.max, share = high > low ? (+element.value - low) / (high - low) : 0;
    return [x + rect.left + 8 + share * Math.max(0, rect.width - 16), y + rect.top + rect.height / 2]; },
  // hit: whether a click at (x, y) lands on the element refRect last measured, not on a cookie
  // banner, sticky footer or overlay drawn over it.
  hit(x, y) { const target = window.__bfTarget; if (!target) return true; let currentDocument = document, element = currentDocument.elementFromPoint(x, y);
    // An element in a same-origin frame: follow the point into the frame, in the frame's own coordinates.
    while (element && element.tagName === 'IFRAME' && target.ownerDocument !== currentDocument) { let frameDocument = null; try { frameDocument = element.contentDocument; } catch (_) {} if (!frameDocument) break;
      const rect = element.getBoundingClientRect(), style = currentDocument.defaultView.getComputedStyle(element);
      x -= rect.left + element.clientLeft + parseFloat(style.paddingLeft); y -= rect.top + element.clientTop + parseFloat(style.paddingTop); currentDocument = frameDocument; element = currentDocument.elementFromPoint(x, y); }
    if (!element) return true;
    if (element === target || target.contains(element)) return true;
    if (element.contains(target)) { const outer = element.getBoundingClientRect(), inner = target.getBoundingClientRect(); return outer.width * outer.height <= Math.max(4 * inner.width * inner.height, 60000); }
    const label = element.closest('label'); return !!label && (label.control === target || label.contains(target)); },
});
`

// js is a script calling pageTools.<call> with args passed as JSON, so no value can break out of the string.
func js(call string, args ...any) string {
	encoded := make([]string, len(args))
	for i, arg := range args {
		encoded[i] = cdp.QuoteJS(arg)
	}

	return "(() => { " + lib + "return pageTools." + call + "(" + strings.Join(encoded, ", ") + "); })()"
}

// Tab is what the clicks need from a browser tab. *cdp.Tab is the real one; tests use a fake.
type Tab interface {
	Eval(ctx context.Context, expr string, out any) error
	Click(ctx context.Context, x, y float64) error
	MoveTo(ctx context.Context, x, y float64) error
	Drag(ctx context.Context, fromX, fromY, toX, toY float64) error
	Wheel(ctx context.Context, dy float64) error
	// ScrollEnd waits for the end of a scroll (cdp/wait.go).
	ScrollEnd(ctx context.Context) error
}

// errMissing: the element measure looks for is not on the page.
var errMissing = errors.New("no such element on the page")

// into scrolls with the mouse wheel until the element measure (a script answering its box) finds is in
// the middle of the viewport, or wholly visible, and returns a point inside it a little off centre, as a
// hand would land.
func into(ctx context.Context, tab Tab, measure string) (float64, float64, error) {
	covered := 0

	for try := 0; try < 24; try++ {
		var box []float64
		if err := tab.Eval(ctx, measure, &box); err != nil {
			return 0, 0, err
		}

		if len(box) < 6 {
			return 0, 0, errMissing
		}

		x, y, width, height, viewHeight := box[0], box[1], box[2], box[3], box[5]

		centerY := y + height/2
		if centerY > viewHeight*0.15 && centerY < viewHeight*0.85 || y >= 0 && y+height <= viewHeight && height > 0 {
			pointX, pointY := land(x, y, width, height)

			var hit bool
			if covered < 3 && tab.Eval(ctx, js("hit", pointX, pointY), &hit) == nil && !hit {
				// Something is drawn over it (a cookie banner, a sticky bar): move it towards the
				// other end of the window.
				covered++

				dy := centerY - viewHeight*0.3
				if centerY < viewHeight/2 {
					dy = centerY - viewHeight*0.7
				}

				if err := aim(ctx, tab, box, false); err != nil {
					return 0, 0, err
				}

				if err := tab.Wheel(ctx, max(-700, min(700, dy))); err != nil {
					return 0, 0, err
				}

				if err := tab.ScrollEnd(ctx); err != nil {
					return 0, 0, err
				}

				continue
			}

			return pointX, pointY, nil
		}

		if err := aim(ctx, tab, box, try == 0); err != nil {
			return 0, 0, err
		}

		dy := max(-700, min(700, centerY-viewHeight/2))
		if err := tab.Wheel(ctx, dy); err != nil {
			return 0, 0, err
		}
		// Smooth scrolling keeps moving after the wheel event: measure again once it has stopped.
		if err := tab.ScrollEnd(ctx); err != nil {
			return 0, 0, err
		}
	}

	return 0, 0, errors.New("could not scroll it into view")
}

// aim puts the mouse where the next wheel turn should land: over the frame the measured element is in,
// when the box names one, or else, when first is true, near the middle of the window.
func aim(ctx context.Context, tab Tab, box []float64, first bool) error {
	if len(box) >= 8 {
		return tab.MoveTo(ctx, box[6], box[7])
	}

	if first {
		return tab.MoveTo(ctx, box[4]*(0.4+0.2*rand.Float64()), box[5]*0.5)
	}

	return nil
}

// ClickRef clicks the element a snapshot named ref (e12) like a person: it wheels the page until the
// element is in view and clear of overlays, then clicks a point inside it.
func ClickRef(ctx context.Context, tab Tab, ref string) error {
	x, y, err := intoRef(ctx, tab, ref)
	if err != nil {
		return err
	}

	return tab.Click(ctx, x, y)
}

// intoRef is into for the element of ref.
func intoRef(ctx context.Context, tab Tab, ref string) (float64, float64, error) {
	x, y, err := into(ctx, tab, js("refRect", ref))
	if errors.Is(err, errMissing) {
		return 0, 0, gone(ref)
	}

	return x, y, err
}

// gone is the error for a ref whose element is no longer on the page.
func gone(ref string) error { return errors.New(ref + " is not on the page now: take a new snapshot") }

// DragRef drags the element of ref with the mouse like a person and drops it on the element of to, or
// dx, dy pixels away when to is empty (a slider's handle, a crop box's corner). It wheels ref into view
// as ClickRef does; to must be in view already. A range input is pressed on its handle.
func DragRef(ctx context.Context, tab Tab, ref, to string, dx, dy float64) error {
	fromX, fromY, err := intoRef(ctx, tab, ref)
	if err != nil {
		return err
	}

	if to == "" {
		var thumb []float64
		if err := tab.Eval(ctx, js("thumb", ref), &thumb); err != nil {
			return err
		}

		if len(thumb) == 2 {
			fromX, fromY = thumb[0], thumb[1]
		}

		return tab.Drag(ctx, fromX, fromY, fromX+dx, fromY+dy)
	}

	var box []float64
	if err := tab.Eval(ctx, js("refRect", to), &box); err != nil {
		return err
	}

	if len(box) < 6 {
		return gone(to)
	}

	toX, toY := land(box[0], box[1], box[2], box[3])
	if toX < 0 || toY < 0 || toX > box[4] || toY > box[5] {
		return errors.New(to + " is not in view: scroll so that both " + ref + " and " + to + " show, then drag again")
	}

	return tab.Drag(ctx, fromX, fromY, toX, toY)
}

// ClickCSS clicks the nth visible element matching css as ClickRef clicks. It reports false when there
// is no such element.
func ClickCSS(ctx context.Context, tab Tab, css string, nth int) (bool, error) {
	return clickMeasured(ctx, tab, js("cssRect", css, nth))
}

// ClickWhere clicks the first visible element matching css for which match, the source of a JavaScript
// function of an element (element => ...), returns true, as ClickRef clicks. It reports false when there
// is none. match runs in the isolated world and is the caller's own code: values in it must be quoted
// (cdp.QuoteJS).
func ClickWhere(ctx context.Context, tab Tab, css, match string) (bool, error) {
	return clickMeasured(ctx, tab, "(() => { "+lib+"const match = ("+match+"\n); return pageTools.cssRect("+cdp.QuoteJS(css)+", 0, match); })()")
}

// clickMeasured clicks the element measure finds, reporting false when there is none.
func clickMeasured(ctx context.Context, tab Tab, measure string) (bool, error) {
	x, y, err := into(ctx, tab, measure)
	if errors.Is(err, errMissing) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return true, tab.Click(ctx, x, y)
}

// land is a random point inside the box a little off centre, as a hand would land.
func land(x, y, width, height float64) (float64, float64) {
	pointX := x + width*(0.3+0.4*rand.Float64())
	if width > 400 {
		pointX = x + 40 + 160*rand.Float64()
	}

	return pointX, y + height*(0.35+0.3*rand.Float64())
}
