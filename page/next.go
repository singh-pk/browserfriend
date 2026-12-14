package page

import (
	"context"
	"fmt"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// nextScript finds the control that shows the next part of a list: a link the page marks rel=next, a
// Next link or button (or one that is only an arrow, ›), or a Load more / Show more button. A disabled
// one, as on the last page, does not count. It returns {ref, label}, or null when there is none.
//
// Several can match: a header and a footer both page. The rel=next link wins, then Next, then Load
// more; among equals the last on the page, where a list's pager sits.
const nextScript = `(() => { ` + lib + `
const NEXT = /^(next|next page|go to next page|older|older posts|older entries|›|»|→|>|>>)$/i;
const MORE = /^(load|show|see|view) more( \w+)?$|^more results$|^show older$/i;
const label = element => (element.getAttribute('aria-label') || element.innerText || element.value || element.title || '').replace(/\s+/g, ' ').trim();
const words = text => text.replace(/^[‹«←<\s]+|[›»→>\s]+$/g, '').trim() || text;
const usable = element => { if (element.disabled || element.getAttribute('aria-disabled') === 'true' || element.closest('[aria-disabled="true"], .disabled')) return false;
  const rect = element.getBoundingClientRect(), style = getComputedStyle(element);
  return rect.width > 0 && rect.height > 0 && style.visibility !== 'hidden' && +style.opacity !== 0; };
let best = null, bestRank = 0;
for (const element of document.querySelectorAll('a[href], button, [role=button], [role=link], input[type=button], input[type=submit]')) {
  if (!usable(element)) continue;
  const text = label(element);
  const rank = (element.matches('a[rel~=next]') ? 3 : 0) || (NEXT.test(text) || NEXT.test(words(text)) ? 2 : 0) || (MORE.test(words(text)) ? 1 : 0);
  if (rank && rank >= bestRank) { best = element; bestRank = rank; }
}
return best && { ref: pageTools.ref(best), label: label(best).slice(0, 60) }; })()`

// NextControl is the ref and label of the control that shows the next part of the list on the page:
// the next page, or more of an endless list. ref is empty when the page has none, as on its last page.
func NextControl(ctx context.Context, tab Tab) (ref, label string, err error) {
	var found *struct {
		Ref   string `json:"ref"`
		Label string `json:"label"`
	}
	if err := tab.Eval(ctx, nextScript, &found); err != nil || found == nil {
		return "", "", err
	}

	return found.Ref, found.Label, nil
}

// moreWait is how long next waits for a Load more button's list to grow: its request can take seconds.
const moreWait = 5 * time.Second

// Size is how many elements the page has and its address, to tell later whether it grew; nil when it
// cannot say.
func Size(ctx context.Context, tab Tab) *PageSize {
	var size PageSize
	if err := tab.Eval(ctx, `({ elements: document.getElementsByTagName('*').length, url: location.href })`, &size); err != nil {
		return nil
	}

	return &size
}

// PageSize is what Size measures.
type PageSize struct {
	Elements int    `json:"elements"`
	URL      string `json:"url"`
}

// AwaitGrowth waits, up to moreWait, until the page has more elements than before: what a Load more
// button asked for has come. A page at another address than before, a new one, returns at once.
func AwaitGrowth(ctx context.Context, tab Tab, before *PageSize) {
	if before == nil {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, moreWait+time.Second)
	defer cancel()

	tab.Eval(ctx, fmt.Sprintf(`new Promise(res => { const end = Date.now() + %d;
  const check = () => document.getElementsByTagName('*').length > %d || location.href !== %s || Date.now() > end ? res(true) : setTimeout(check, 100); check(); })`,
		moreWait.Milliseconds(), before.Elements, cdp.QuoteJS(before.URL)), nil)
}
