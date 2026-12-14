package page

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Scrolled is what a turn of the wheel did, in terms a program can loop on.
type Scrolled struct {
	Moved int  `json:"moved"` // pixels the view moved, down positive
	Grew  bool `json:"grew"`  // the page loaded more (an endless list, a "more" that loads on scroll)
	End   bool `json:"end"`   // it can go no further that way, even after waiting for more to load
}

// Scroller is what Scroll needs of a tab: the wheel where the pointer is, and waiting on the page.
type Scroller interface {
	Tab
	Pointer() (float64, float64)
	WaitFor(ctx context.Context, condition string) (bool, error)
	Skim(ctx context.Context) error // waits as a person skims what shows before scrolling on
	Shown()                         // marks that the page showed something new
}

// growWait is how long Scroll waits, at the bottom, for the page to load more.
const growWait = 2500 * time.Millisecond

// Scroll turns the wheel by dy pixels where the pointer is, as a person does, and reports what it did.
// What moves is what the wheel scrolls there: a scrolling box under the pointer, else the page. At the
// bottom it waits a little for the page to load more, so End means the list has ended, not that it
// was still loading.
func Scroll(ctx context.Context, tab Scroller, dy float64) (Scrolled, error) {
	x, y := tab.Pointer()

	if err := tab.Skim(ctx); err != nil {
		return Scrolled{}, err
	}

	var before []float64
	if err := tab.Eval(ctx, js("scrollState", x, y), &before); err != nil {
		return Scrolled{}, err
	}

	defer tab.Shown()

	if err := tab.Wheel(ctx, dy); err != nil {
		return Scrolled{}, err
	}

	if err := tab.ScrollEnd(ctx); err != nil {
		return Scrolled{}, err
	}

	var after []float64
	if err := tab.Eval(ctx, js("scrollState"), &after); err != nil {
		return Scrolled{}, err
	}

	if len(before) < 4 || len(after) < 4 {
		return Scrolled{}, errors.New("could not measure the scroll")
	}

	top, height, view := after[0], after[1], after[2]
	scrolled := Scrolled{Moved: int(after[0] - before[0] + after[3] - before[3]), Grew: height > before[1]}

	if dy < 0 {
		scrolled.End = top <= 0
		return scrolled, nil
	}

	if top+view < height-2 || scrolled.Grew {
		return scrolled, nil
	}

	// At the bottom: an endless list loads its next part now.
	waitCtx, cancel := context.WithTimeout(ctx, growWait)
	defer cancel()

	grew, err := tab.WaitFor(waitCtx, "window.__bfScroller && window.__bfScroller.scrollHeight > "+strconv.FormatFloat(height, 'f', -1, 64))
	if err != nil && ctx.Err() == nil {
		return scrolled, err
	}

	scrolled.Grew, scrolled.End = grew, !grew

	return scrolled, nil
}

// FindOptions say what Find looks for.
type FindOptions struct {
	Text   string // words to find, in any case
	Regex  string // or a regular expression (RE2), matched as written
	Around int    // lines to show before and after each match
	Scroll bool   // scroll down until it shows, or the page ends
	Max    int    // turns of the wheel at most when scrolling; 0 means 30
	Links  bool   // add each link's target after its ref
	Read   Options
}

// Found is what Find found: the matching lines in snapshot form, with their refs.
type Found struct {
	URL     string   `json:"url"`
	Title   string   `json:"title"`
	Matches []string `json:"matches"`
	Scrolls int      `json:"scrolls"`
	End     bool     `json:"end"` // it scrolled to the end of the page
	Captcha bool     `json:"-"`
}

// maxFound is how many lines Find returns at most.
const maxFound = 40

// Find looks through the whole page (as TakeSnapshot reads it) for lines with the text, and returns
// them with their refs. With Scroll it turns the wheel a screen at a time, as a person reading down
// would, until a line matches, the page ends or Max turns are spent.
func Find(ctx context.Context, tab Scroller, options FindOptions) (Found, error) {
	match, err := matcher(options.Text, options.Regex)
	if err != nil {
		return Found{}, err
	}

	turns := options.Max
	if turns <= 0 {
		turns = 30
	}

	read := options.Read
	read.Full = true

	var found Found

	for {
		snapshot, err := Read(ctx, tab, read)
		if err != nil {
			return found, err
		}

		found.URL, found.Title, found.Captcha = snapshot.URL, snapshot.Title, found.Captcha || snapshot.Captcha
		found.Matches = matching(snapshot, match, options.Around, options.Links)

		if len(found.Matches) > 0 || !options.Scroll || found.End || found.Scrolls >= turns {
			return found, nil
		}

		var view float64
		if err := tab.Eval(ctx, "innerHeight", &view); err != nil {
			return found, err
		}

		scrolled, err := Scroll(ctx, tab, max(300, view*0.8))
		if err != nil {
			return found, err
		}

		found.Scrolls++
		found.End = scrolled.End
	}
}

// matcher is the test a line passes: it holds text in any case, or matches pattern.
func matcher(text, pattern string) (func(string) bool, error) {
	switch {
	case text != "" && pattern != "":
		return nil, errors.New("find takes text or regex, not both")
	case pattern != "":
		expression, err := regexp.Compile(pattern)
		if err != nil {
			return nil, errors.New("regex: " + err.Error())
		}

		return expression.MatchString, nil
	case strings.TrimSpace(text) != "":
		lowered := strings.ToLower(text)
		return func(line string) bool { return strings.Contains(strings.ToLower(line), lowered) }, nil
	}

	return nil, errors.New("find needs text or regex")
}

// matching is the lines of snapshot that match, each with around lines on either side; a gap between
// runs of lines is marked "…".
func matching(snapshot Snapshot, match func(string) bool, around int, links bool) []string {
	lines := snapshot.TextLines(links)

	keep := make([]bool, len(lines))

	for i, line := range lines {
		if match(line) {
			for j := max(0, i-around); j <= min(len(lines)-1, i+around); j++ {
				keep[j] = true
			}
		}
	}

	var out []string

	last := -1

	for i, kept := range keep {
		if !kept {
			continue
		}

		if len(out) >= maxFound {
			return append(out, "… (more matches: give fewer, longer words, or a regex)")
		}

		if last >= 0 && i > last+1 {
			out = append(out, "…")
		}

		out = append(out, lines[i])
		last = i
	}

	return out
}
