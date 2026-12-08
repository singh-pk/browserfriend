// Package page drives a page in a tab like a person: the mouse wheel brings an element into view and
// clear of overlays, and a click lands on a point inside it, a little off centre, as a hand would. It
// works on the leak-free connection in package cdp: scripts run only in an isolated world.
package page

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/singh-pk/browserfriend/cdp"
)

// lib is the helper library every script starts with. It runs in the isolated world, so the page cannot
// see it; the element last measured is kept in the world's own globals between calls.
const lib = `const pageTools = window.__bfPage || (window.__bfPage = (() => {
  return {
    // ref: an element's ref, the same for as long as the document lives; element: the element of a ref.
    ref(element) { const refs = window.__bfRefs || (window.__bfRefs = { all: [], ids: new WeakMap() }); let id = refs.ids.get(element);
      if (id === undefined) { id = refs.all.push(new WeakRef(element)); refs.ids.set(element, id); } return 'e' + id; },
    element(ref) { const element = window.__bfRefs?.all[+String(ref).slice(1) - 1]?.deref(); return element && element.isConnected ? element : null; },
    // refRect: the box of the element of a ref, kept as the target hit() checks.
    refRect(ref) { const element = this.element(ref); if (!element) return null; window.__bfTarget = element; const rect = element.getBoundingClientRect(); return [rect.left, rect.top, rect.width, rect.height, innerWidth, innerHeight]; },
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
  };
})());
`

// js is a script calling pageTools.<call> with args passed as JSON, so no value can break out of the string.
func js(call string, args ...any) string {
	encoded := make([]string, len(args))
	for i, arg := range args {
		encoded[i] = cdp.QuoteJS(arg)
	}

	return "(() => { " + lib + "return pageTools." + call + "(" + strings.Join(encoded, ", ") + "); })()"
}

// Tab is what a Driver needs from a browser tab. *cdp.Tab is the real one; tests use a fake.
type Tab interface {
	Eval(ctx context.Context, expr string, out any) error
	Click(ctx context.Context, x, y float64) error
	MoveTo(ctx context.Context, x, y float64) error
	Wheel(ctx context.Context, dy float64) error
	Pointer() (float64, float64)
	// ScrollEnd waits for the end of a scroll (cdp/wait.go).
	ScrollEnd(ctx context.Context) error
}

var _ Tab = (*cdp.Tab)(nil)

// Driver acts on the page in one tab.
type Driver struct {
	Tab Tab
}

// into scrolls with the mouse wheel until the box rectJS returns ([left, top, width, height, innerWidth,
// innerHeight]) is in the middle of the viewport, or wholly visible, and returns a point inside it a
// little off centre, as a hand would land.
func (d Driver) into(ctx context.Context, rectJS, salt string) (float64, float64, error) {
	covered := 0

	for try := 0; try < 24; try++ {
		var box []float64
		if err := d.Tab.Eval(ctx, rectJS, &box); err != nil {
			return 0, 0, err
		}

		if len(box) < 6 {
			return 0, 0, fmt.Errorf("the element went away")
		}

		x, y, width, height, viewWidth, viewHeight := box[0], box[1], box[2], box[3], box[4], box[5]

		centerY := y + height/2
		if centerY > viewHeight*0.15 && centerY < viewHeight*0.85 || y >= 0 && y+height <= viewHeight && height > 0 {
			pointX, pointY := land(x, y, width, height, salt)

			var hit bool
			if covered < 3 && d.Tab.Eval(ctx, js("hit", pointX, pointY), &hit) == nil && !hit {
				// Something is drawn over it (a cookie banner, a sticky bar): move it towards the
				// other end of the window.
				covered++

				dy := centerY - viewHeight*0.3
				if centerY < viewHeight/2 {
					dy = centerY - viewHeight*0.7
				}

				if err := d.Tab.Wheel(ctx, max(-700, min(700, dy))); err != nil {
					return 0, 0, err
				}

				if err := d.Tab.ScrollEnd(ctx); err != nil {
					return 0, 0, err
				}

				continue
			}

			return pointX, pointY, nil
		}

		if try == 0 {
			if err := d.Tab.MoveTo(ctx, viewWidth*(0.4+0.2*fraction(salt, 3)), viewHeight*0.5); err != nil {
				return 0, 0, err
			}
		}

		dy := max(-700, min(700, centerY-viewHeight/2))
		if err := d.Tab.Wheel(ctx, dy); err != nil {
			return 0, 0, err
		}
		// Smooth scrolling keeps moving after the wheel event: measure again once it has stopped.
		if err := d.Tab.ScrollEnd(ctx); err != nil {
			return 0, 0, err
		}
	}

	return 0, 0, fmt.Errorf("could not scroll it into view")
}

// ClickRef clicks the element a snapshot named ref (e12) like a person: it wheels the page until the
// element is in view and clear of overlays, then clicks a point inside it. It reports false when the
// document no longer has it.
func (d Driver) ClickRef(ctx context.Context, ref string) (bool, error) {
	rect := js("refRect", ref)

	var box []float64
	if err := d.Tab.Eval(ctx, rect, &box); err != nil || len(box) < 6 {
		return false, err
	}

	x, y, err := d.into(ctx, rect, ref+strconv.Itoa(rand.IntN(1<<30))) // a new spot on the element each call
	if err != nil {
		return false, err
	}

	return true, d.Tab.Click(ctx, x, y)
}

// land is a point inside the box a little off centre, as a hand would land; the same box and key land
// on the same point.
func land(x, y, width, height float64, key string) (float64, float64) {
	pointX := x + width*(0.3+0.4*fraction(key, 1))
	if width > 400 {
		pointX = x + 40 + 160*fraction(key, 1)
	}

	return pointX, y + height*(0.35+0.3*fraction(key, 2))
}

// fraction is a stable pseudo-random fraction per key, so repeated runs land in the same spot.
func fraction(key string, salt int) float64 {
	hash := uint32(2166136261) + uint32(salt)
	for i := 0; i < len(key); i++ {
		hash = (hash ^ uint32(key[i])) * 16777619
	}

	return float64(hash%1000) / 1000
}
