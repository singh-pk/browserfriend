package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// NoOptionError is Select's error when the dropdown has no option the text names: Options lists the
// ones it has, so a caller can show them or pick another.
type NoOptionError struct {
	Option  string
	Options []string
}

func (e *NoOptionError) Error() string {
	listed, _ := json.Marshal(e.Options)

	return fmt.Sprintf("no option %q; the options are %s", e.Option, listed)
}

// typeAhead is how long a dropdown keeps the keys typed into it as one search: Chrome's is a second.
const typeAhead = 1100 * time.Millisecond

// Select picks option in the dropdown (a native select) a snapshot named ref like a person at a
// keyboard. It focuses the dropdown without a click (a click opens the list on some systems and not
// others, and an Enter on a closed list submits its form), then types the shortest start of the option's
// text no other option shares: the dropdown picks it as it is typed, and a long text typed whole can
// pause long enough for the dropdown to start its search again. A dropdown it typed into less than
// typeAhead ago is given the rest of that time first, or the new keys would add to the old. The option is
// the one whose text is option, case ignored, or else the first that starts with it. A dropdown that
// shows it already gets no keys. It returns the option's text, read back from the dropdown; a
// *NoOptionError when none matches.
func Select(ctx context.Context, tab Tab, ref, option string) (string, error) {
	target, local, err := Resolve(ctx, tab, ref)
	if err != nil {
		return "", err
	}

	raw, err := Query(ctx, target, `const element = el(`+cdp.QuoteJS(local)+`); if (!element || element.tagName !== 'SELECT') return null;
const options = [...element.options].map(o => o.text.trim()), want = `+cdp.QuoteJS(strings.ToLower(strings.TrimSpace(option)))+`;
let i = options.findIndex(o => o.toLowerCase() === want); if (i < 0) i = options.findIndex(o => o.toLowerCase().startsWith(want));
if (i < 0) return { options };
if (element.selectedIndex === i) return { type: '', text: options[i] };
const lowered = options.map(o => o.toLowerCase()); let length = 1;
while (length < lowered[i].length && lowered.some((o, j) => j !== i && o.startsWith(lowered[i].slice(0, length)))) length++;
const last = window.__bfTyped?.get(element) ?? 0;
element.focus(); return { type: options[i].slice(0, length), text: options[i], wait: Math.max(0, last + `+strconv.FormatInt(typeAhead.Milliseconds(), 10)+` - Date.now()) };`)
	if err != nil {
		return "", err
	}

	if string(raw) == "null" {
		return "", errors.New(ref + " is not a dropdown on the page now: take a new snapshot (for a custom dropdown, click it, then click the option)")
	}

	var pick struct {
		Type, Text string
		Options    []string
		Wait       float64
	}

	if err := json.Unmarshal(raw, &pick); err != nil {
		return "", err
	}

	if pick.Text == "" {
		return "", &NoOptionError{Option: option, Options: pick.Options}
	}

	if pick.Type == "" {
		return pick.Text, nil
	}

	if pick.Wait > 0 {
		select {
		case <-time.After(time.Duration(pick.Wait) * time.Millisecond):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}

	if err := tab.Type(ctx, pick.Type); err != nil {
		return "", err
	}

	got, err := Query(ctx, target, `const element = el(`+cdp.QuoteJS(local)+`); if (!element) return '';
(window.__bfTyped ||= new WeakMap()).set(element, Date.now()); return element.selectedOptions[0]?.text.trim() ?? ''`)
	if err != nil {
		return "", err
	}

	if string(got) != strconv.Quote(pick.Text) {
		return "", fmt.Errorf("typing %q did not pick %q (the dropdown shows %s)", pick.Type, pick.Text, got)
	}

	return pick.Text, nil
}
