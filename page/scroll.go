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

// matcher finds where a line holds text in any case, or matches pattern: the [start, end] of each hit,
// none when the line does not match.
func matcher(text, pattern string) (func(string) [][]int, error) {
	switch {
	case text != "" && pattern != "":
		return nil, errors.New("find takes text or regex, not both")
	case pattern != "":
		expression, err := regexp.Compile(pattern)
		if err != nil {
			return nil, errors.New("regex: " + err.Error())
		}

		return func(line string) [][]int { return expression.FindAllStringIndex(line, -1) }, nil
	case strings.TrimSpace(text) != "":
		expression := regexp.MustCompile("(?i)" + regexp.QuoteMeta(text))
		return func(line string) [][]int { return expression.FindAllStringIndex(line, -1) }, nil
	}

	return nil, errors.New("find needs text or regex")
}

// longLine is the length past which a matching line is cut down to what is around its hits, and
// aroundHit how much is kept on either side of each.
const (
	longLine  = 400
	aroundHit = 150
)

// control is a control in a snapshot line, [name](ref), which a cut must not split.
var control = regexp.MustCompile(`\[[^\]]*\]\([^)]*\)`)

// excerpt is line cut down to the parts around hits, each widened to whole words and whole controls,
// with "…" where text was left out. A short line comes back whole.
func excerpt(line string, hits [][]int) string {
	if len(line) <= longLine || len(hits) == 0 {
		return line
	}

	controls := control.FindAllStringIndex(line, -1)

	// widen moves a cut at i, in the direction step, to a space outside every control (or an end).
	widen := func(i, step int) int {
		inside := func(i int) bool {
			for _, span := range controls {
				if i > span[0] && i < span[1] {
					return true
				}
			}

			return false
		}

		for i > 0 && i < len(line) && (line[i] != ' ' || inside(i)) {
			i += step
		}

		return max(0, min(len(line), i))
	}

	var parts [][2]int

	for _, hit := range hits {
		start, end := widen(max(0, hit[0]-aroundHit), -1), widen(min(len(line), hit[1]+aroundHit), 1)
		if len(parts) > 0 && start <= parts[len(parts)-1][1] {
			parts[len(parts)-1][1] = max(parts[len(parts)-1][1], end)
			continue
		}

		parts = append(parts, [2]int{start, end})
	}

	pieces := make([]string, len(parts))
	for i, part := range parts {
		pieces[i] = strings.TrimSpace(line[part[0]:part[1]])
	}

	cut := strings.Join(pieces, " … ")
	if parts[0][0] > 0 {
		cut = "… " + cut
	}

	if parts[len(parts)-1][1] < len(line) {
		cut += " …"
	}

	return cut
}

// matching is the lines of snapshot that match, each with around lines on either side; a gap between
// runs of lines is marked "…". A long matching line is cut down to what is around its hits.
func matching(snapshot Snapshot, match func(string) [][]int, around int, links bool) []string {
	lines := snapshot.TextLines(links)

	keep := make([]bool, len(lines))

	hits := make([][][]int, len(lines))

	for i, line := range lines {
		if hits[i] = match(line); len(hits[i]) > 0 {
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

		out = append(out, excerpt(lines[i], hits[i]))
		last = i
	}

	return out
}
