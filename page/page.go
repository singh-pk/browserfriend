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
  // root: the shadow root of element, open or closed (a closed one once RevealClosed handed it over).
  root(element) { return element.shadowRoot || window.__bfClosed?.get(element) || null; },
  // place: where the document sits on the page, as Go's Frame sets window.__bfFrame before each script
  // in a frame from another origin ({x, y} of its corner, the clip of the page it shows, the window's
  // size); the page itself sits at (0, 0) and shows the window.
  place() { return window.__bfFrame || { x: 0, y: 0, clip: { left: 0, top: 0, right: innerWidth, bottom: innerHeight }, view: [innerWidth, innerHeight] }; },
  // target: the box of element, kept as the target hit() checks; refRect and cssRect measure with it.
  // It ends with a point over the frame element is in, when it is in one and that frame shows: the wheel
  // scrolls only what is under the mouse.
  target(element, within) { if (!element) return null; window.__bfTarget = element; const rect = within || element.getBoundingClientRect(), [x, y] = this.offset(element), place = this.place(),
    box = [rect.left + x, rect.top + y, rect.width, rect.height, ...place.view], frame = element.ownerDocument.defaultView.frameElement; let clip = place.clip;
    if (frame) { const outer = frame.getBoundingClientRect(), [frameX, frameY] = this.offset(frame);
      clip = { left: Math.max(clip.left, outer.left + frameX), top: Math.max(clip.top, outer.top + frameY), right: Math.min(clip.right, outer.right + frameX), bottom: Math.min(clip.bottom, outer.bottom + frameY) }; }
    else if (!window.__bfFrame) return box;
    return clip.right > clip.left && clip.bottom > clip.top ? [...box, (clip.left + clip.right) / 2, (clip.top + clip.bottom) / 2] : box; },
  // offset: how far the corner of the document element is in sits from the page's, through each
  // same-origin frame around it and from where the document itself sits.
  offset(element) { let x = 0, y = 0, frame = element.ownerDocument.defaultView.frameElement; while (frame) { const rect = frame.getBoundingClientRect(), style = frame.ownerDocument.defaultView.getComputedStyle(frame);
    x += rect.left + frame.clientLeft + parseFloat(style.paddingLeft); y += rect.top + frame.clientTop + parseFloat(style.paddingTop); frame = frame.ownerDocument.defaultView.frameElement; }
    const place = this.place(); return [x + place.x, y + place.y]; },
  // frameBox: where the document of the frame element of ref sits, for Go's Frame: the corner of its
  // content, the part of the page it shows, the window's size. Null when it is gone.
  frameBox(ref) { const element = this.element(ref); if (!element) return null; const rect = element.getBoundingClientRect(), style = getComputedStyle(element), [x, y] = this.offset(element), place = this.place(),
    left = x + rect.left + element.clientLeft + parseFloat(style.paddingLeft), top = y + rect.top + element.clientTop + parseFloat(style.paddingTop);
    return { x: left, y: top, view: place.view, clip: { left: Math.max(place.clip.left, left), top: Math.max(place.clip.top, top), right: Math.min(place.clip.right, x + rect.left + element.clientLeft + element.clientWidth), bottom: Math.min(place.clip.bottom, y + rect.top + element.clientTop + element.clientHeight) } }; },
  // closedHosts: elements that may hold a closed shadow root, each offered once: what shows on the page
  // while nothing of its own inside draws (a root draws instead of its children), and custom elements.
  closedHosts(limit) { const found = [], checked = window.__bfChecked || (window.__bfChecked = new WeakSet()), plain = /^(IMG|INPUT|IFRAME|FRAME|VIDEO|AUDIO|CANVAS|BR|HR|SCRIPT|STYLE|LINK|META|SOURCE|TEXTAREA|SELECT|OPTION|OBJECT|EMBED|PICTURE|svg)$/;
    const draws = node => node.nodeType === Node.ELEMENT_NODE ? node.getClientRects().length > 0 : node.nodeType === Node.TEXT_NODE && !!node.data.trim() && (() => { const range = document.createRange(); range.selectNodeContents(node); return range.getClientRects().length > 0; })();
    const visit = root => { for (const element of root.querySelectorAll('*')) { if (found.length >= limit) return; const open = this.root(element); if (open) { visit(open); continue; }
      if (checked.has(element) || plain.test(element.tagName) || !element.localName.includes('-') && [...element.childNodes].some(draws)) continue;
      const box = element.getBoundingClientRect(); if (box.width * box.height < 100 || !element.checkVisibility()) continue; checked.add(element); found.push(element); } };
    visit(document); return found; },
  refRect(ref) { const element = this.element(ref), label = this.labelFor(element); return label ? this.target(label, this.words(label, element)) : this.target(element); },
  // labelFor: the label a person clicks for element, a checkbox, radio or file input that cannot take a
  // click itself (hidden, or a pixel or two, as forms hide the real input behind a styled label); null
  // for anything else, or when no label of it shows. A see-through one with a box of its own still takes
  // the click where its label draws it.
  labelFor(element) { if (!element || element.tagName !== 'INPUT' || !['checkbox', 'radio', 'file'].includes(element.type)) return null;
    const box = element.getBoundingClientRect(); if (element.checkVisibility({ visibilityProperty: true }) && box.width >= 4 && box.height >= 4) return null;
    return [...(element.labels || [])].find(label => label.checkVisibility({ opacityProperty: true, visibilityProperty: true }) && label.getBoundingClientRect().width > 0) || null; },
  // words: the box of the first words of label that are its own, not a link's or a button's in it (a
  // click on "the terms" in "I agree to the terms" opens them) nor its control's; null when it has none.
  words(label, control) { const walker = label.ownerDocument.createTreeWalker(label, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) { if (!node.data.trim() || node.parentElement.closest('a, button, select, textarea, [role=link], [role=button]') || control.contains(node)) continue;
      const range = label.ownerDocument.createRange(); range.selectNodeContents(node); const rect = range.getClientRects()[0]; if (rect && rect.width > 0 && rect.height > 0) return rect; }
    return null; },
  // cssRect: the nth visible element matching css (and match, a function of an element, when given).
  cssRect(css, nth, match) { return this.target([...document.querySelectorAll(css)].filter(element => element.checkVisibility({ visibilityProperty: true }) && (!match || match(element)))[nth]); },
  // thumb: where the handle of a range input is now (a press elsewhere on its track would jump it);
  // null for anything else.
  thumb(ref) { const element = this.element(ref); if (!element || element.type !== 'range') return null; const rect = element.getBoundingClientRect(), [x, y] = this.offset(element),
    low = element.min === '' ? 0 : +element.min, high = element.max === '' ? 100 : +element.max, share = high > low ? (+element.value - low) / (high - low) : 0;
    return [x + rect.left + 8 + share * Math.max(0, rect.width - 16), y + rect.top + rect.height / 2]; },
  // hit: whether a click at (x, y) lands on the element refRect last measured, not on a cookie
  // banner, sticky footer or overlay drawn over it.
  hit(x, y) { const target = window.__bfTarget; if (!target) return true; const place = this.place(); x -= place.x; y -= place.y;
    let currentDocument = document, element = this.deepest(currentDocument, x, y);
    // An element in a same-origin frame: follow the point into the frame, in the frame's own coordinates.
    while (element && element.tagName === 'IFRAME' && target.ownerDocument !== currentDocument) { let frameDocument = null; try { frameDocument = element.contentDocument; } catch (_) {} if (!frameDocument) break;
      const rect = element.getBoundingClientRect(), style = currentDocument.defaultView.getComputedStyle(element);
      x -= rect.left + element.clientLeft + parseFloat(style.paddingLeft); y -= rect.top + element.clientTop + parseFloat(style.paddingTop); currentDocument = frameDocument; element = this.deepest(currentDocument, x, y); }
    if (!element) return true;
    if (this.holds(target, element)) return true;
    if (this.holds(element, target)) { const outer = element.getBoundingClientRect(), inner = target.getBoundingClientRect(); return outer.width * outer.height <= Math.max(4 * inner.width * inner.height, 60000); }
    const label = element.closest('label'); return !!label && (label.control === target || label.contains(target)); },
  // scroller: what the wheel at (x, y) scrolls: the nearest box under it that scrolls down, else the page.
  scroller(x, y) { const page = document.scrollingElement || document.documentElement; for (let element = this.deepest(document, x, y); element && element !== document.body && element !== page; element = element.parentElement || element.getRootNode().host) {
    if (/(auto|scroll|overlay)/.test(getComputedStyle(element).overflowY) && element.scrollHeight > element.clientHeight + 1) return element; } return page; },
  // scrollState: [top, height, view] of the scroller, and the page's top when it is a box of its own.
  // Given (x, y) it finds the scroller; without, it measures the one found last.
  scrollState(x, y) { const page = document.scrollingElement || document.documentElement; if (x !== undefined || !window.__bfScroller?.isConnected) window.__bfScroller = this.scroller(x ?? innerWidth / 2, y ?? innerHeight / 2);
    const element = window.__bfScroller; return [element.scrollTop, element.scrollHeight, element.clientHeight, element === page ? 0 : page.scrollTop]; },
  // holds: whether inner is outer or inside it, across shadow roots: a click on a component lands on
  // what its shadow root draws, which contains() alone does not count as inside it.
  holds(outer, inner) { for (let node = inner; node; node = node.parentNode || (node.nodeType === Node.DOCUMENT_FRAGMENT_NODE ? node.host : null)) if (node === outer) return true; return false; },
  // deepest: the element at (x, y) in a document, followed into shadow roots, open or closed.
  deepest(root, x, y) { let element = root.elementFromPoint(x, y); for (let depth = 0, shadow = element && this.root(element); shadow && depth < 8; depth++, shadow = this.root(element)) { const inner = shadow.elementFromPoint(x, y); if (!inner || inner === element) break; element = inner; } return element; },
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

// Tab is what the clicks and Select need from a browser tab. *cdp.Tab is the real one; tests use a fake.
type Tab interface {
	Eval(ctx context.Context, expr string, out any) error
	Click(ctx context.Context, x, y float64) error
	Type(ctx context.Context, text string) error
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
// element is in view and clear of overlays, then clicks a point inside it. A checkbox, radio or file
// input that cannot take a click itself (hidden or tiny, behind a styled label) is clicked
// on its label's own words, as a person would.
func ClickRef(ctx context.Context, tab Tab, ref string) error {
	x, y, _, err := intoRef(ctx, tab, ref)
	if err != nil {
		return err
	}

	return tab.Click(ctx, x, y)
}

// intoRef is into for the element of ref, in the frame Resolve finds, which it returns too.
func intoRef(ctx context.Context, tab Tab, ref string) (float64, float64, Tab, error) {
	target, local, err := Resolve(ctx, tab, ref)
	if err != nil {
		return 0, 0, nil, err
	}

	x, y, err := into(ctx, target, js("refRect", local))
	if errors.Is(err, errMissing) {
		return 0, 0, nil, gone(ref)
	}

	return x, y, target, err
}

// gone is the error for a ref whose element is no longer on the page.
func gone(ref string) error { return errors.New(ref + " is not on the page now: take a new snapshot") }

// DragRef drags the element of ref with the mouse like a person and drops it on the element of to, or
// dx, dy pixels away when to is empty (a slider's handle, a crop box's corner). It wheels ref into view
// as ClickRef does; to must be in view already. A range input is pressed on its handle.
func DragRef(ctx context.Context, tab Tab, ref, to string, dx, dy float64) error {
	fromX, fromY, target, err := intoRef(ctx, tab, ref)
	if err != nil {
		return err
	}

	if to == "" {
		var thumb []float64
		if err := target.Eval(ctx, js("thumb", ref[strings.LastIndex(ref, ".")+1:]), &thumb); err != nil {
			return err
		}

		if len(thumb) == 2 {
			fromX, fromY = thumb[0], thumb[1]
		}

		return tab.Drag(ctx, fromX, fromY, fromX+dx, fromY+dy)
	}

	toTarget, toLocal, err := Resolve(ctx, tab, to)
	if err != nil {
		return err
	}

	var box []float64
	if err := toTarget.Eval(ctx, js("refRect", toLocal), &box); err != nil {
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
