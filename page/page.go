// Package page drives a page in a tab like a person: the mouse wheel brings an element into view and
// clear of overlays, and a click lands on a point inside it, a little off centre, as a hand would. It
// works on the engine's own leak-free connection (package cdp): scripts run only in an isolated world.
package page

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/singh-pk/browserfriend/cdp"
)

// visJS defines vis(el): the element takes up room on the page and is not hidden by its style.
const visJS = `const vis = el => { if (!el) return false; const r = el.getBoundingClientRect(); const s = getComputedStyle(el); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none'; };`

// Visible is the test, as a JavaScript function of an element, for the elements ClickCSS and ClickWhere
// count: more than 4 px each way and not hidden by its style. A caller filtering matches itself uses it
// too, so it counts the same elements.
const Visible = `e => { const r = e.getBoundingClientRect(), s = getComputedStyle(e); return r.width > 4 && r.height > 4 && s.visibility !== 'hidden' && s.display !== 'none'; }`

// lib is the helper library every script starts with. It runs in the isolated world, so the page cannot
// see it; the element last measured is kept in the world's own globals between calls.
var lib = strings.ReplaceAll(strings.ReplaceAll(`const PG = window.__bfPage || (window.__bfPage = (() => {
  VIS
  return {
    // cssRect: the box of the nth visible element matching css (and match, when given), kept as the
    // target hit() checks.
    cssRect(css, nth, match) { const el = [...document.querySelectorAll(css)].filter(COUNTED).filter(e => !match || match(e))[nth];
      if (!el) return null; window.__bfTarget = el; const r = el.getBoundingClientRect(); return [r.left, r.top, r.width, r.height, innerWidth, innerHeight]; },
    // ref: an element's ref, the same for as long as the document lives; el: the element of a ref.
    ref(el) { const S = window.__bfRefs || (window.__bfRefs = { all: [], ids: new WeakMap() }); let r = S.ids.get(el);
      if (r === undefined) { r = S.all.push(new WeakRef(el)); S.ids.set(el, r); } return 'e' + r; },
    el(ref) { const e = window.__bfRefs?.all[+String(ref).slice(1) - 1]?.deref(); return e && e.isConnected ? e : null; },
    // refRect: the box of the element of a ref, kept as the target hit() checks.
    refRect(ref) { const el = this.el(ref); if (!el) return null; window.__bfTarget = el; const r = el.getBoundingClientRect(); return [r.left, r.top, r.width, r.height, innerWidth, innerHeight]; },
    // hit: whether a click at (x, y) lands on the element cssRect last measured, not on a cookie
    // banner, sticky footer or overlay drawn over it.
    hit(x, y) { const t = window.__bfTarget; if (!t) return true; let d = document, e = d.elementFromPoint(x, y);
      // An element in a same-origin frame: follow the point into the frame, in the frame's own coordinates.
      while (e && e.tagName === 'IFRAME' && t.ownerDocument !== d) { let c = null; try { c = e.contentDocument; } catch (_) {} if (!c) break;
        const r = e.getBoundingClientRect(), s = d.defaultView.getComputedStyle(e);
        x -= r.left + e.clientLeft + parseFloat(s.paddingLeft); y -= r.top + e.clientTop + parseFloat(s.paddingTop); d = c; e = d.elementFromPoint(x, y); }
      if (!e) return true;
      if (e === t || t.contains(e)) return true;
      if (e.contains(t)) { const a = e.getBoundingClientRect(), b = t.getBoundingClientRect(); return a.width * a.height <= Math.max(4 * b.width * b.height, 60000); }
      const l = e.closest('label'); return !!l && (l.control === t || l.contains(t)); },
  };
})());
`, "VIS", visJS), "COUNTED", Visible)

// js is a script calling PG.<call> with args passed as JSON, so no value can break out of the string.
func js(call string, args ...any) string {
	enc := make([]string, len(args))
	for i, a := range args {
		enc[i] = cdp.JS(a)
	}
	return "(() => { " + lib + "return PG." + call + "(" + strings.Join(enc, ", ") + "); })()"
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
	T Tab
}

// into scrolls with the mouse wheel until the box rectJS returns ([left, top, width, height, innerWidth,
// innerHeight]) is in the middle of the viewport, or wholly visible, and returns a point inside it a
// little off centre, as a hand would land.
func (d Driver) into(ctx context.Context, rectJS, salt string) (float64, float64, error) {
	covered := 0
	for try := 0; try < 24; try++ {
		var r []float64
		if err := d.T.Eval(ctx, rectJS, &r); err != nil {
			return 0, 0, err
		}
		if len(r) < 6 {
			return 0, 0, fmt.Errorf("the element went away")
		}
		x, y, w, h, vw, vh := r[0], r[1], r[2], r[3], r[4], r[5]
		cy := y + h/2
		if len(r) > 6 && r[6] != 0 {
			// The element is in a frame, outside the part of it that shows: r is the frame, and r[6] how far
			// to scroll inside it. Wheel over the frame; while the frame is out of view, scroll it in first.
			top, bot := max(y, 0), min(y+h, vh)
			dy := r[6]
			if bot-top < 10 {
				dy = cy - vh/2
				if err := d.T.MoveTo(ctx, vw*(0.4+0.2*frac(salt, 3)), vh*0.5); err != nil {
					return 0, 0, err
				}
			} else if px, py := d.T.Pointer(); px < x || px > x+w || py < top || py > bot {
				if err := d.T.MoveTo(ctx, x+w*(0.3+0.4*frac(salt, 3)), top+(bot-top)*0.5); err != nil {
					return 0, 0, err
				}
			}
			if err := d.T.Wheel(ctx, max(-700, min(700, dy))); err != nil {
				return 0, 0, err
			}
			if err := d.T.ScrollEnd(ctx); err != nil {
				return 0, 0, err
			}
			continue
		}
		if cy > vh*0.15 && cy < vh*0.85 || y >= 0 && y+h <= vh && h > 0 {
			px, py := land(x, y, w, h, salt)
			var hit bool
			if covered < 3 && d.T.Eval(ctx, js("hit", px, py), &hit) == nil && !hit {
				// Something is drawn over it (a cookie banner, a sticky bar): move it towards the
				// other end of the window.
				covered++
				dy := cy - vh*0.3
				if cy < vh/2 {
					dy = cy - vh*0.7
				}
				if err := d.T.Wheel(ctx, max(-700, min(700, dy))); err != nil {
					return 0, 0, err
				}
				if err := d.T.ScrollEnd(ctx); err != nil {
					return 0, 0, err
				}
				continue
			}
			return px, py, nil
		}
		if try == 0 {
			if err := d.T.MoveTo(ctx, vw*(0.4+0.2*frac(salt, 3)), vh*0.5); err != nil {
				return 0, 0, err
			}
		}
		dy := max(-700, min(700, cy-vh/2))
		if err := d.T.Wheel(ctx, dy); err != nil {
			return 0, 0, err
		}
		// Smooth scrolling keeps moving after the wheel event: measure again once it has stopped.
		if err := d.T.ScrollEnd(ctx); err != nil {
			return 0, 0, err
		}
	}
	return 0, 0, fmt.Errorf("could not scroll it into view")
}

// ClickCSS clicks the nth visible element matching css like a person: it wheels the page until the
// element is in view and clear of overlays, then clicks a point inside it. It reports false when there is
// no such element.
func (d Driver) ClickCSS(ctx context.Context, css string, nth int) (bool, error) {
	return d.click(ctx, css, js("cssRect", css, nth))
}

// ClickWhere is ClickCSS on the first visible element matching css for which match, the source of a
// JavaScript function of an element (e => ...), returns true; false when there is none. match runs in
// the isolated world and is the caller's own code: values in it must be quoted (cdp.JS).
func (d Driver) ClickWhere(ctx context.Context, css, match string) (bool, error) {
	return d.click(ctx, css, "(() => { "+lib+"const match = ("+match+"\n); return PG.cssRect("+cdp.JS(css)+", 0, match); })()")
}

// ClickRef clicks the element a snapshot named ref (e12) like ClickCSS; false when the document no
// longer has it.
func (d Driver) ClickRef(ctx context.Context, ref string) (bool, error) {
	return d.click(ctx, ref, js("refRect", ref))
}

// click clicks the element rect, a script measuring it, finds.
func (d Driver) click(ctx context.Context, css, rect string) (bool, error) {
	var r []float64
	if err := d.T.Eval(ctx, rect, &r); err != nil || len(r) < 6 {
		return false, err
	}
	x, y, err := d.into(ctx, rect, css+strconv.Itoa(rand.IntN(1<<30))) // a new spot on the element each call
	if err != nil {
		return false, err
	}
	return true, d.T.Click(ctx, x, y)
}

// land is a point inside the box a little off centre, as a hand would land; the same box and key land
// on the same point.
func land(x, y, w, h float64, key string) (float64, float64) {
	px := x + w*(0.3+0.4*frac(key, 1))
	if w > 400 {
		px = x + 40 + 160*frac(key, 1)
	}
	return px, y + h*(0.35+0.3*frac(key, 2))
}

// frac is a stable pseudo-random fraction per key, so repeated runs land in the same spot.
func frac(key string, salt int) float64 {
	h := uint32(2166136261) + uint32(salt)
	for i := 0; i < len(key); i++ {
		h = (h ^ uint32(key[i])) * 16777619
	}
	return float64(h%1000) / 1000
}
