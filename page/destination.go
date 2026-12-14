package page

import (
	"context"

	"github.com/singh-pk/browserfriend/cdp"
)

// destinationScript is the address a click on the element of a ref would load: a link's (not one
// that stays on the page, such as #section), or the form's a submit button sends. "" when the click
// likely loads nothing, or the element is gone.
const destinationScript = `((ref) => { ` + lib + `
const element = pageTools.element(ref); if (!element) return '';
const link = element.closest('a[href], area[href]');
if (link) { const to = new URL(link.href, location.href), here = new URL(location.href); to.hash = ''; here.hash = '';
  return /^https?:$/.test(to.protocol) && to.href !== here.href ? to.href : ''; }
const button = element.closest('button, input[type=submit], input[type=image]');
if (button && button.form && (button.type === 'submit' || button.type === 'image')) return new URL(button.formAction || button.form.action || location.href, location.href).href;
return ''; })`

// Destination is the address a click on ref would load, by the element's link or form: the click
// waits out the site's gap for it, as open does. "" when it likely loads no page.
func Destination(ctx context.Context, tab Tab, ref string) string {
	target, local, err := Resolve(ctx, tab, ref)
	if err != nil {
		return ""
	}

	var address string
	if err := target.Eval(ctx, destinationScript+"("+cdp.QuoteJS(local)+")", &address); err != nil {
		return ""
	}

	return address
}
