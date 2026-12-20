package browserfriend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/target"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/internal/clock"
	"github.com/singh-pk/browserfriend/mcptool"
	"github.com/singh-pk/browserfriend/page"
)

// actFunctions are the functions that act on a page as a person would, each returning where the tab is
// after.
func (s *Session) actFunctions() []Function {
	keys := []string{"Enter", "Tab", "Backspace", "Escape", "Space", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Home", "End"}

	return []Function{
		function(true, mcptool.Func{
			Name: "open", Summary: "load a URL",
			Description: "Loads url in tab, or in a new tab (its own window) when tab is left out. Returns {tab, url, title}.",
			Schema:      objectSchema([]string{"url"}, mcptool.Object{"url": stringSchema("http(s) address; https:// is added when it has no scheme.")}),
		}, s.open),

		function(true, mcptool.Func{
			Name: "click", Summary: "click a control",
			Description: "Clicks the control like a person: scrolls it into view, clear of overlays. Returns {tab, url, title, changed}: changed is the lines it added to the page (often all you need to read).",
			Schema:      objectSchema([]string{"ref"}, mcptool.Object{"ref": refArg}),
		}, s.click),

		function(true, mcptool.Func{
			Name: "type", Summary: "type into a field",
			Description: "Clicks the field and types text key by key at a person's pace. Returns {tab, url, title, changed}: changed is the lines it added to the page (often all you need to read). " +
				"To sign in, pass saved instead of text: the username or password the person saved for the page's site, which you never see.",
			Schema: objectSchema([]string{"ref"}, mcptool.Object{
				"ref": refArg, "text": stringSchema("What to type; a newline is Shift+Enter."),
				"saved":  mcptool.Object{"type": "string", "enum": []string{"username", "password"}, "description": "Type the person's saved username or password for this site instead of text."},
				"clear":  mcptool.Object{"type": "boolean", "description": "Empty the field first."},
				"submit": mcptool.Object{"type": "boolean", "description": "Press Enter after."},
			}),
		}, s.typeText),

		function(true, mcptool.Func{
			Name: "select", Summary: "pick an option in a dropdown",
			Description: "Picks the option of a dropdown (a select) by its text, typing it as a person would on the focused dropdown. Returns {tab, url, title, changed}: changed is the lines it added to the page (often all you need to read).",
			Schema:      objectSchema([]string{"ref", "option"}, mcptool.Object{"ref": refArg, "option": stringSchema("The option's text, or its start.")}),
		}, s.selectOption),

		function(true, mcptool.Func{
			Name: "press", Summary: "press a key",
			Description: "Presses a named key in the focused element. Returns {tab, url, title, changed}: changed is the lines it added to the page (often all you need to read).",
			Schema:      objectSchema([]string{"key"}, mcptool.Object{"key": mcptool.Object{"type": "string", "enum": keys}}),
		}, s.press),

		function(true, mcptool.Func{
			Name: "scroll", Summary: "scroll the page",
			Description: "Scrolls with the mouse wheel by dy pixels (negative is up) where the mouse is. Returns {tab, url, title, moved, grew, end}: " +
				"moved is pixels, grew is true when the page loaded more, end is true when it can go no further (after waiting for more to load). " +
				"Loop on it in code, e.g. while (!bf.scroll().end) {...}.",
			Schema: objectSchema(nil, mcptool.Object{"dy": mcptool.Object{"type": "number", "default": 600, "description": "Pixels; 600 when left out."}}),
		}, s.scroll),

		function(true, mcptool.Func{
			Name: "find", Summary: "find text on the page, scrolling if asked",
			Description: "The lines of the whole page that hold text (any case) or match regex, in snapshot form with their refs: much smaller than a snapshot. " +
				"A long line comes back as the words around each match. " +
				"With scroll, scrolls down a screen at a time like a person until a line matches or the page ends: one call for an endless feed. " +
				"Returns {tab, url, title, matches: [line], scrolls, end}.",
			Schema: objectSchema(nil, mcptool.Object{
				"text":   stringSchema("Words to find, in any case."),
				"regex":  stringSchema("Or a regular expression (RE2), e.g. \\$\\d+ for prices."),
				"around": mcptool.Object{"type": "integer", "description": "Lines to show before and after each match; 0 when left out."},
				"scroll": mcptool.Object{"type": "boolean", "description": "Scroll down until it shows or the page ends."},
				"max":    mcptool.Object{"type": "integer", "description": "Screens to scroll at most; 30 when left out."},
				"links":  mcptool.Object{"type": "boolean", "description": "Add each link's target after its ref."},
			}),
		}, s.find),

		function(true, mcptool.Func{
			Name: "next", Summary: "go to the next page of a list, or load more of it",
			Description: "Clicks the page's next-page link or its Load more button like a person, when it has one. Returns {found, label, tab, url, title, changed}: " +
				"found is false on the last page, so loop in code: while ((await bf.next()).found) {...}. On a new page changed is empty: read it with find or snapshot.",
			Schema: objectSchema(nil, mcptool.Object{}),
		}, s.next),

		function(true, mcptool.Func{
			Name: "back", Summary: "go back a page",
			Description: "Goes back one page, as the back button does. Returns {tab, url, title}.", Schema: objectSchema(nil, mcptool.Object{}),
		}, s.back),

		function(true, mcptool.Func{
			Name: "wait", Summary: "wait for text or time",
			Description: "Waits until the page shows text (up to 30 s), or for ms milliseconds. Returns {tab, url, title}.",
			Schema:      objectSchema(nil, mcptool.Object{"text": stringSchema("Text to wait for."), "ms": mcptool.Object{"type": "integer", "minimum": 0, "maximum": 30000}}),
		}, s.wait),

		function(true, mcptool.Func{
			Name: "upload", Summary: "put files on a file input", Minor: true,
			Description: "Puts local files on the file input, as choosing them in the file picker does. Returns {tab, url, title}.",
			Schema:      objectSchema([]string{"ref", "files"}, mcptool.Object{"ref": refArg, "files": mcptool.Object{"type": "array", "items": mcptool.Object{"type": "string"}, "description": "Absolute paths."}}),
		}, s.upload),

		function(true, mcptool.Func{
			Name: "close", Summary: "close a tab", Minor: true,
			Description: "Closes the tab.", Schema: objectSchema([]string{"tab"}, mcptool.Object{"tab": stringSchema("The tab to close (t1...).")}),
		}, s.close),
	}
}

func (s *Session) open(ctx context.Context, arguments args) (any, error) {
	address := arguments.URL
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}

	if parsed, err := url.Parse(address); err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("open takes an http or https address")
	}

	s.mutex.Lock()
	allow := s.sessionSettings.Sites.Allow
	s.mutex.Unlock()

	if parsed, _ := url.Parse(address); !allowedSite(parsed.Hostname(), allow) {
		return nil, errors.New("open: the person keeps the agent to " + strings.Join(allow, ", ") + " (sites.allow): ask them before going elsewhere")
	}

	var (
		tab *cdp.Tab
		id  string
		err error
	)
	if arguments.Tab == "" {
		tab, id, err = s.newTab(ctx)
	} else {
		tab, id, err = s.tab(ctx, arguments.Tab)
	}

	if err != nil {
		return nil, err
	}

	defer s.keepFocus(ctx)()

	before := s.openPages(ctx)

	if err := s.pace(ctx, address); err != nil {
		return nil, err
	}

	if err := tab.Open(ctx, address); err != nil {
		return nil, err
	}

	return s.settle(ctx, tab, id, before)
}

// newTab opens a tab in a window of its own and makes it the current one.
func (s *Session) newTab(ctx context.Context) (*cdp.Tab, string, error) {
	connection, err := s.browser(ctx)
	if err != nil {
		return nil, "", err
	}

	// The session keeps at most tabs.max tabs of its own open: the one used longest ago makes room.
	for {
		s.mutex.Lock()
		limit := s.sessionSettings.Tabs.Max
		s.mutex.Unlock()

		oldest, count := s.ownTabs(connection)
		if count < limit {
			break
		}

		if err := s.closeTab(ctx, oldest[0]); err != nil {
			return nil, "", err
		}

		s.note("closed %s to keep to %d tabs: it was used longest ago", oldest[0], limit)
	}

	s.mutex.Lock()
	inWindow := s.sessionSettings.Tabs.Open == "tab"
	s.mutex.Unlock()

	newTab := connection.NewWindow
	if inWindow {
		newTab = func(ctx context.Context) (*cdp.Tab, error) { return connection.NewTab(ctx, false) }
	}

	tab, err := newTab(ctx)
	if err != nil {
		return nil, "", err
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	id := s.name(string(tab.TargetID))
	s.attached[id], s.currentTab = tab, id

	return tab, id, nil
}

// name gives the browser's tab targetID the session's next short id (t1, t2, ...) and returns it
// (s.mutex held).
func (s *Session) name(targetID string) string {
	s.tabCount++
	id := "t" + strconv.Itoa(s.tabCount)
	s.targetIDs[id], s.used[id] = targetID, time.Now()

	return id
}

// click clicks ref like a person (scrolled into view, clear of overlays).
func (s *Session) click(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	// A person looks over what the page last showed before clicking on, and a click that loads a page
	// waits out the site's gap as open does.
	if err := tab.Look(ctx); err != nil {
		return nil, err
	}

	if address := page.Destination(ctx, tab, arguments.Ref); address != "" {
		if err := s.pace(ctx, address); err != nil {
			return nil, err
		}
	}

	defer s.keepFocus(ctx)()

	before, seen := s.openPages(ctx), s.pageLines(ctx, tab)

	if err := page.ClickRef(ctx, tab, arguments.Ref); err != nil {
		return nil, err
	}

	result, err := s.settleChanged(ctx, tab, id, before, seen)
	if changed, ok := result.(changedStatus); ok && len(changed.Changed) > 0 {
		tab.Shown()
	}

	return result, err
}

// typeText is the type function (type is a Go keyword).
func (s *Session) typeText(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	defer s.keepFocus(ctx)()

	before, seen := s.openPages(ctx), s.pageLines(ctx, tab)

	field, err := s.field(ctx, tab, arguments.Ref)
	if err != nil {
		return nil, err
	}

	text := arguments.Text

	switch {
	case text != "" && arguments.Saved != "":
		return nil, errors.New("type takes text or saved, not both")
	case arguments.Saved != "":
		if text, err = s.savedText(ctx, tab, arguments.Ref, arguments.Saved, field); err != nil {
			return nil, err
		}
	case field.Password && s.passwords() == "refuse":
		return nil, errors.New(arguments.Ref + " takes a password, and the settings refuse to type passwords: ask the person to type it")
	case field.Password && s.passwords() == "saved":
		return nil, errors.New(arguments.Ref + " takes a password, and the settings allow only saved ones: type it with saved: \"password\"")
	}

	if err := page.ClickRef(ctx, tab, arguments.Ref); err != nil {
		return nil, err
	}

	if arguments.Clear {
		if err := tab.SelectAll(ctx); err != nil {
			return nil, err
		}

		if err := tab.Press(ctx, "Backspace"); err != nil {
			return nil, err
		}
	}

	if err := tab.Type(ctx, text); err != nil {
		return nil, err
	}

	if arguments.Submit {
		if err := tab.Press(ctx, "Enter"); err != nil {
			return nil, err
		}
	}

	return s.settleChanged(ctx, tab, id, before, seen)
}

// fieldInfo is what type needs to know of a field: whether it takes a password (a password input, or a
// field that asks for a current or new password) and the host of the document it is in.
type fieldInfo struct {
	Password bool   `json:"password"`
	Host     string `json:"host"`
}

func (s *Session) field(ctx context.Context, tab *cdp.Tab, ref string) (fieldInfo, error) {
	var field fieldInfo

	target, local, err := page.Resolve(ctx, tab, ref)
	if err != nil {
		return field, err
	}

	raw, err := page.Query(ctx, target, `const element = pageTools.element(`+cdp.QuoteJS(local)+`);
return {password: !!element && (element.type === 'password' || /\b(current|new)-password\b/.test(element.getAttribute('autocomplete') || '')), host: location.hostname}`)
	if err != nil {
		return field, err
	}

	return field, json.Unmarshal(raw, &field)
}

// passwords is the passwords setting: allow, saved or refuse.
func (s *Session) passwords() string {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.sessionSettings.Passwords
}

// savedText is the person's saved username or password (which) for the site of the field ref, which
// field describes. Both the page and the field's own document must be on the site, so a page cannot
// take the password with a frame of the site, nor the site's page with a frame of another; a password
// goes only into a field that takes one, where the page does not show it, and is remembered to be cut
// from what the session returns.
func (s *Session) savedText(ctx context.Context, tab *cdp.Tab, ref, which string, field fieldInfo) (string, error) {
	if which == "password" && s.passwords() == "refuse" {
		return "", errors.New("the settings refuse to type passwords, saved ones too: ask the person to type it")
	}

	if which == "password" && !field.Password {
		return "", errors.New(ref + " does not take a password: a saved password goes only into a password field")
	}

	var pageHost string
	if err := tab.Eval(ctx, "location.hostname", &pageHost); err != nil {
		return "", err
	}

	site, signIn, err := savedSignIn(field.Host)
	if err != nil {
		return "", err
	}

	switch {
	case site == "":
		return "", fmt.Errorf("the person has saved no sign-in for %s: ask them to sign in themselves, or to save one with: browserfriend password add %s", field.Host, field.Host)
	case guardedSite(pageHost, []string{site}) == "":
		return "", fmt.Errorf("%s is in a frame of %s, another site: the sign-in saved for %s is typed only on its own pages", ref, pageHost, site)
	case which == "username" && signIn.Username == "":
		return "", fmt.Errorf("the sign-in saved for %s has no username", site)
	case which == "username":
		return signIn.Username, nil
	}

	s.mutex.Lock()
	if !slices.Contains(s.secrets, signIn.Password) {
		s.secrets = append(s.secrets, signIn.Password)
	}
	s.mutex.Unlock()

	return signIn.Password, nil
}

// selectOption is the select function (select is a Go keyword). It focuses the dropdown without a
// click (a click opens the list on some systems and not others, and an Enter on a closed list submits
// its form), then types the shortest start of the option's text no other option shares: the dropdown
// picks it as it is typed.
func (s *Session) selectOption(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	defer s.keepFocus(ctx)()

	before, seen := s.openPages(ctx), s.pageLines(ctx, tab)

	var pick struct {
		Type, Text string
		Options    []string
	}

	target, ref, err := page.Resolve(ctx, tab, arguments.Ref)
	if err != nil {
		return nil, err
	}

	raw, err := page.Query(ctx, target, `const element = pageTools.element(`+cdp.QuoteJS(ref)+`); if (!element || element.tagName !== 'SELECT') return null;
const options = [...element.options].map(o => o.text.trim()), want = `+cdp.QuoteJS(strings.ToLower(arguments.Option))+`;
let i = options.findIndex(o => o.toLowerCase() === want); if (i < 0) i = options.findIndex(o => o.toLowerCase().startsWith(want));
if (i < 0) return {options};
const lowered = options.map(o => o.toLowerCase()); let length = 1;
while (length < lowered[i].length && lowered.some((o, j) => j !== i && o.startsWith(lowered[i].slice(0, length)))) length++;
element.focus(); return {type: options[i].slice(0, length), text: options[i]};`)
	if err == nil && string(raw) == "null" {
		err = errors.New(arguments.Ref + " is not a dropdown on the page now: take a new snapshot (for a custom dropdown, click it, then click the option)")
	}

	if err == nil {
		err = json.Unmarshal(raw, &pick)
	}

	if err == nil && pick.Text == "" {
		err = s.noOption(id, arguments.Option, pick.Options)
	}

	if err != nil {
		return nil, err
	}

	if err := tab.Type(ctx, pick.Type); err != nil {
		return nil, err
	}

	got, err := page.Query(ctx, target, `return pageTools.element(`+cdp.QuoteJS(ref)+`)?.selectedOptions[0]?.text.trim() ?? ''`)
	if err == nil && string(got) != strconv.Quote(pick.Text) {
		err = fmt.Errorf("typing %q did not pick %q (the dropdown shows %s)", pick.Type, pick.Text, got)
	}

	if err != nil {
		return nil, err
	}

	return s.settleChanged(ctx, tab, id, before, seen)
}

func (s *Session) press(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	defer s.keepFocus(ctx)()

	before, seen := s.openPages(ctx), s.pageLines(ctx, tab)

	if err := tab.Press(ctx, arguments.Key); err != nil {
		return nil, err
	}

	return s.settleChanged(ctx, tab, id, before, seen)
}

// maxChanged is how many new lines an action's result lists at most.
const maxChanged = 20

// pageLines is the lines of the whole page now, as a snapshot reads them, and last its address; nil when
// it cannot be read.
func (s *Session) pageLines(ctx context.Context, tab *cdp.Tab) []string {
	s.mutex.Lock()
	checkboxes := s.sessionSettings.Captchas == "checkbox"
	s.mutex.Unlock()

	snapshot, err := page.Read(ctx, tab, page.Options{Full: true, Checkboxes: checkboxes})
	if err != nil {
		return nil
	}

	return append(snapshot.TextLines(false), snapshot.URL)
}

// settleChanged is settle, with the lines the action added to the page (a count that went up, an error
// under a field, the results of a search), so no snapshot is needed to see what it did. A page that
// changed its address gets none: it is another page.
func (s *Session) settleChanged(ctx context.Context, tab *cdp.Tab, id string, before map[target.ID]bool, seen []string) (any, error) {
	settled, err := s.settle(ctx, tab, id, before)
	if err != nil || len(seen) == 0 {
		return settled, err
	}

	now := s.pageLines(ctx, tab)
	if len(now) == 0 || now[len(now)-1] != seen[len(seen)-1] {
		// The action loaded another page: the next load on its site waits the site's gap.
		s.loaded(settled.(status).URL)

		return settled, nil
	}

	count := map[string]int{}
	for _, line := range seen[:len(seen)-1] {
		count[refless(line)]++
	}

	changed := []string{}

	for _, line := range now[:len(now)-1] {
		if key := refless(line); count[key] > 0 {
			count[key]--
			continue
		}

		if len(changed) == maxChanged {
			changed = append(changed, "… (more: snapshot() shows the page)")
			break
		}

		screened, err := s.screen(id, line)
		if err != nil {
			return nil, err
		}

		changed = append(changed, screened.(string))
	}

	return changedStatus{settled.(status), changed}, nil
}

// changedStatus is where a tab is after an action, and the lines the action added to the page.
type changedStatus struct {
	status
	Changed []string `json:"changed"`
}

// refs matches the refs in snapshot lines, which renumber when the page changes above them.
var refs = regexp.MustCompile(`\]\((?:e[0-9]+\.)*e[0-9]+\)`)

// refless is a snapshot line without its refs, so a line that only moved is not reported as changed.
func refless(line string) string {
	return refs.ReplaceAllString(line, "]()")
}

func (s *Session) scroll(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	scrolled, err := page.Scroll(ctx, tab, arguments.DeltaY)
	if err != nil {
		return nil, err
	}

	where, err := s.status(ctx, tab, id)

	return struct {
		status
		page.Scrolled
	}{where, scrolled}, err
}

// next clicks the control that shows the next part of the list on the page, if there is one.
func (s *Session) next(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	ref, label, err := page.NextControl(ctx, tab)
	if err != nil {
		return nil, err
	}

	if ref == "" {
		here, err := s.status(ctx, tab, id)
		if err != nil {
			return nil, err
		}

		return struct {
			Found bool `json:"found"`
			status
		}{false, here}, nil
	}

	label, err = screenedText(s, id, label)
	if err != nil {
		return nil, err
	}

	defer s.keepFocus(ctx)()

	// A person looks the page over before going on, and the next part is a request to the site like a
	// page load: it waits out the site's gap too, the longer one after a captcha.
	if err := tab.Look(ctx); err != nil {
		return nil, err
	}

	before, seen, size := s.openPages(ctx), s.pageLines(ctx, tab), page.Size(ctx, tab)
	if size != nil {
		if err := s.pace(ctx, size.URL); err != nil {
			return nil, err
		}
	}

	if err := page.ClickRef(ctx, tab, ref); err != nil {
		return nil, err
	}

	if !tab.Loading() {
		page.AwaitGrowth(ctx, tab, size)
	}

	tab.Shown()

	result, err := s.settleChanged(ctx, tab, id, before, seen)
	if err != nil {
		return nil, err
	}

	data, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}

	fields := map[string]any{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}

	fields["found"], fields["label"] = true, label

	return fields, nil
}

// screenedText is text from a page after the guard: what the model may read of it.
func screenedText(s *Session, id, text string) (string, error) {
	screened, err := s.screen(id, text)
	if err != nil {
		return "", err
	}

	return screened.(string), nil
}

// find returns the lines of the page that match, scrolling down for them when asked.
func (s *Session) find(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	s.mutex.Lock()
	checkboxes := s.sessionSettings.Captchas == "checkbox"
	s.mutex.Unlock()

	found, err := page.Find(ctx, tab, page.FindOptions{
		Text: arguments.Text, Regex: arguments.Regex, Around: arguments.Around, Scroll: arguments.Scroll, Max: arguments.Max,
		Links: arguments.Links, Read: page.Options{Checkboxes: checkboxes},
	})
	if err != nil {
		return nil, err
	}

	if found.Captcha {
		s.sawCaptcha(found.URL)
		s.note("%s: the page shows a captcha; snapshot() shows it", id)
	}

	title, err := s.screen(id, found.Title)
	if err != nil {
		return nil, err
	}

	matches := make([]string, len(found.Matches))
	for i, line := range found.Matches {
		screened, err := s.screen(id, line)
		if err != nil {
			return nil, err
		}

		matches[i] = screened.(string)
	}

	return map[string]any{"tab": id, "url": found.URL, "title": title, "matches": matches, "scrolls": found.Scrolls, "end": found.End}, nil
}

func (s *Session) back(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	if err := tab.Back(ctx); err != nil {
		return nil, err
	}

	return s.status(ctx, tab, id)
}

func (s *Session) wait(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	if arguments.Text == "" {
		if err := clock.Sleep(ctx, time.Duration(arguments.Milliseconds)*time.Millisecond); err != nil {
			return nil, err
		}

		return s.status(ctx, tab, id)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	ok, err := tab.WaitFor(waitCtx, "document.body && document.body.innerText.includes("+cdp.QuoteJS(arguments.Text)+")")
	if err == nil && !ok {
		err = fmt.Errorf("%q did not appear within 30 s", arguments.Text)
	}

	if err != nil {
		return nil, err
	}

	return s.status(ctx, tab, id)
}

func (s *Session) upload(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	if err := s.mayUpload(arguments.Files); err != nil {
		return nil, err
	}

	if err := page.Upload(ctx, tab, arguments.Ref, arguments.Files); err != nil {
		return nil, err
	}

	return s.status(ctx, tab, id)
}

func (s *Session) close(ctx context.Context, arguments args) (any, error) {
	_, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	return "closed " + id, s.closeTab(ctx, id)
}

// closeTab closes the session's tab id and forgets it.
func (s *Session) closeTab(ctx context.Context, id string) error {
	targetID, tab, connection := s.forget(id)

	if tab != nil {
		return tab.Close(ctx)
	}

	if connection == nil || targetID == "" {
		return nil
	}

	connection.Release(target.ID(targetID))

	return connection.Call(ctx, "Target.closeTarget", map[string]any{"targetId": targetID}, nil)
}

// forget drops the session's tab id from its tabs, and returns what it knew of it.
func (s *Session) forget(id string) (string, *cdp.Tab, *cdp.Browser) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	targetID, tab := s.targetIDs[id], s.attached[id]
	delete(s.targetIDs, id)
	delete(s.attached, id)
	delete(s.used, id)

	if s.currentTab == id {
		s.currentTab = ""
	}

	return targetID, tab, s.connection
}

// ownTabs is the session's own tabs (not handed to the person), the one used longest ago first, and
// how many there are.
func (s *Session) ownTabs(connection *cdp.Browser) ([]string, int) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	var own []string

	for id, targetID := range s.targetIDs {
		if connection.Owns(target.ID(targetID)) {
			own = append(own, id)
		}
	}

	slices.SortFunc(own, func(a, b string) int { return s.used[a].Compare(s.used[b]) })

	return own, len(own)
}

// idleCheck is how often closeIdleTabs looks for tabs unused for tabs.idle_minutes, and for a browser
// with no page open.
const idleCheck = 10 * time.Second

// unusedGrace is how long the browser keeps running with no page open and no call: a program that
// closes its last tab and opens another a moment later finds it still running.
const unusedGrace = 30 * time.Second

// closeIdleTabs closes the session's own tabs once unused for tabs.idle_minutes, and the browser once it
// has no page open (closeUnused), until ctx ends.
func (s *Session) closeIdleTabs(ctx context.Context) {
	ticker := time.NewTicker(idleCheck)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.closeIdle(ctx, now)
			s.closeUnused(ctx, now)
		}
	}
}

// closeUnused closes the browser when no call has reached for it in unusedGrace before now and no page
// is open in it: only one browserfriend started, not one the person opened (see browser.CloseIfUnused).
// macOS keeps an app running with no window left, where the person cannot see it to quit it. With no
// connection of its own, the session looks at the browser on its port too: one left by a browserfriend
// process that was ended before it could close it, closed once found unused at every look for
// unusedGrace. A call that comes while the browser closes waits for it, then starts it again.
func (s *Session) closeUnused(ctx context.Context, now time.Time) {
	s.mutex.Lock()
	connection, last := s.connection, s.lastUse

	if now.Sub(last) < unusedGrace || s.closing != nil {
		s.mutex.Unlock()
		return
	}

	closing := make(chan struct{})
	s.closing = closing
	s.mutex.Unlock()

	defer func() {
		s.mutex.Lock()
		s.closing = nil
		s.mutex.Unlock()

		close(closing)
	}()

	config := s.browserConfig()

	if connection != nil && !connection.Closed() {
		if _, own := s.ownTabs(connection); own > 0 {
			return // closeIdle closes them after tabs.idle_minutes, then this the browser
		}

		if closed, _ := browser.CloseIfUnused(ctx, config, connection); closed {
			connection.Close()
		}

		return
	}

	// Another session on the home may be using this browser between two tabs: it is closed only when
	// found unused at every look for unusedGrace.
	webSocket, err := browser.Owned(config)
	if err != nil {
		s.leftUnused = time.Time{}
		return // none running, or not one browserfriend started
	}

	left, err := cdp.Connect(ctx, webSocket, &cdp.Tabs{})
	if err != nil {
		return
	}
	defer left.Close()

	if ok, _ := browser.Unused(ctx, config, left); !ok {
		s.leftUnused = time.Time{}
		return
	}

	if s.leftUnused.IsZero() {
		s.leftUnused = now
	}

	if now.Sub(s.leftUnused) >= unusedGrace {
		s.leftUnused = time.Time{}

		browser.CloseIfUnused(ctx, config, left)
	}
}

// closeIdle closes the session's own tabs unused for tabs.idle_minutes at now, and notes it. When that
// is all of them, browser.Finish closes them, and the browser too as finish does: only one the session
// started, with nothing left open for the person. Finish knows which tabs it is closing, where tabs
// closed just before would still be listed as open, and keep the browser.
func (s *Session) closeIdle(ctx context.Context, now time.Time) {
	s.mutex.Lock()
	minutes, connection := s.sessionSettings.Tabs.IdleMinutes, s.connection
	s.mutex.Unlock()

	if minutes == 0 || connection == nil || connection.Closed() {
		return
	}

	own, _ := s.ownTabs(connection)

	var idle []string

	for _, id := range own {
		s.mutex.Lock()
		last := s.used[id]
		s.mutex.Unlock()

		if now.Sub(last) < time.Duration(minutes)*time.Minute {
			break // the rest were used later
		}

		idle = append(idle, id)
	}

	if len(idle) == 0 {
		return
	}

	if len(idle) == len(own) {
		for _, id := range idle {
			s.forget(id)
		}

		if done, _ := browser.Finish(ctx, s.browserConfig(), connection); done {
			connection.Close()
		}
	} else {
		idle = slices.DeleteFunc(idle, func(id string) bool { return s.closeTab(ctx, id) != nil })
	}

	slices.Sort(idle)
	s.note("closed %s: unused for %d minutes", strings.Join(idle, ", "), minutes)
}

// noOption is the error for an option the dropdown does not have, naming the ones it has: page text,
// so they go through the guard.
func (s *Session) noOption(id, option string, options []string) error {
	listed, err := json.Marshal(options)
	if err == nil {
		var screened any

		if screened, err = s.screen(id, json.RawMessage(listed)); err == nil {
			return fmt.Errorf("no option %q; the options are %s", option, screened)
		}
	}

	return err
}

// toFront brings the tab an action is about to work on (its tab argument, or the current one) to the
// front of its window when another tab hides it, with tabs.open "tab": the session's tabs share a window,
// and a hidden tab takes no input. With windows of their own they are never hidden by the session.
func (s *Session) toFront(ctx context.Context, arguments json.RawMessage) {
	s.mutex.Lock()
	inWindow, connection, id := s.sessionSettings.Tabs.Open == "tab", s.connection, s.currentTab
	s.mutex.Unlock()

	if !inWindow || connection == nil {
		return
	}

	var named struct {
		Tab string `json:"tab"`
	}
	if json.Unmarshal(arguments, &named) == nil && named.Tab != "" {
		id = named.Tab
	}

	s.mutex.Lock()
	tab := s.attached[id]
	s.mutex.Unlock()

	var state string
	if tab == nil || tab.Eval(ctx, "document.visibilityState", &state) != nil || state != "hidden" {
		return
	}

	defer s.keepFocus(ctx)()

	connection.Call(ctx, "Target.activateTarget", map[string]any{"targetId": tab.TargetID}, nil)
}
