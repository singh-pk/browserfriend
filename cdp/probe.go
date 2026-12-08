package cdp

import (
	"context"
	"encoding/json"
	"fmt"
)

// MainWorld runs code in the page's own JavaScript world (through a script element, as a page script
// would) and returns the string the code passes to done(s). It leaves a trace a page can watch, so use it
// only on pages the agent owns, such as a blank tab.
func (t *Tab) MainWorld(ctx context.Context, code string) (string, error) {
	attribute := "data-" + randomName()
	pageScript := fmt.Sprintf(`(() => { const done = s => document.documentElement.setAttribute(%q, String(s)); %s })()`, attribute, code)
	script := fmt.Sprintf(`(() => {
  const root = document.documentElement;
  const s = document.createElement('script');
  s.textContent = %s;
  (document.head || root).appendChild(s);
  s.remove();
  const v = root.getAttribute(%q);
  root.removeAttribute(%q);
  return v;
})()`, QuoteJS(pageScript), attribute, attribute)

	var out *string
	if err := t.Eval(ctx, script, &out); err != nil {
		return "", err
	}

	if out == nil {
		return "", fmt.Errorf("the page script did not run (a content security policy may block it)")
	}

	return *out, nil
}

// QuoteJS is value as a JavaScript literal (its JSON), to put a value into a script: no string can break out of
// its quotes, and "</script>" is escaped.
func QuoteJS(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("cdp.QuoteJS: %v", err)) // a caller passed a value JSON can't hold
	}

	return string(encoded)
}

// RuntimeWatched reports whether some DevTools client has the Runtime domain on in this tab, the way
// pages test for it (rebrowser's runtimeEnableLeak): with Runtime on, Chrome serializes every console
// argument for its listeners, which formats an error's stack (Error.prepareStackTrace runs) and reads
// its name extra times. This package never enables Runtime, so true means another DevTools client (a
// debugger, an automation tool) is attached to the tab.
func (t *Tab) RuntimeWatched(ctx context.Context) (bool, error) {
	result, err := t.MainWorld(ctx, `let prepared = 0, names = 0, probe;
const saved = Object.getOwnPropertyDescriptor(Error, 'prepareStackTrace');
Object.defineProperty(Error, 'prepareStackTrace', { configurable: true, writable: true,
  value: (e, frames) => { if (e === probe) prepared++; return ''; } });
try { probe = new Error('probe'); console.debug(probe); }
finally { if (saved) Object.defineProperty(Error, 'prepareStackTrace', saved); else delete Error.prepareStackTrace; }
class ProbeError extends Error { get name() { names++; return 'ProbeError'; } }
for (let i = 0; i < 2; i++) console.debug(new ProbeError('probe'));
done(prepared > 0 || names / 2 > 1.5);`)
	if err != nil {
		return false, err
	}

	return result == "true", nil
}
