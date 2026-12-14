package browserfriend

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// next pages through a list to its last page, waits for a next page that is slow to come, where the Next link is disabled, and loads an endless
// list until its Load more button goes; a carousel's Next slide button is not a page's next. Run with
// BF_CDP_TEST=1.
func TestNextInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			if r.URL.Query().Get("page") == "2" {
				// The head comes at once and the body late, as a large page streams in.
				time.Sleep(800 * time.Millisecond)
				fmt.Fprint(w, `<!doctype html><title>Slow 2</title>`+strings.Repeat(" ", 4096))
				w.(http.Flusher).Flush()
				time.Sleep(1500 * time.Millisecond)
				fmt.Fprint(w, `<p>slow item 2</p>`)

				return
			}

			fmt.Fprint(w, `<!doctype html><title>Slow 1</title><p>slow item 1</p><a href="?page=2">Next</a>`)

			return
		}

		if r.URL.Path == "/more" {
			fmt.Fprint(w, `<!doctype html><title>More</title><button aria-label="Next slide">›</button><ul id="list"><li>row 1</li></ul>
<button id="more" onclick="setTimeout(() => { const n = list.children.length + 1; list.insertAdjacentHTML('beforeend', '<li>row ' + n + '</li>'); if (n === 4) this.remove(); }, 900)">Load more</button>`)

			return
		}

		number, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if number == 0 {
			number = 1
		}

		next := fmt.Sprintf(`<a href="?page=%d">Next ›</a>`, number+1)
		if number == 3 {
			next = `<a aria-disabled="true">Next ›</a>`
		}

		fmt.Fprintf(w, `<!doctype html><title>Page %d</title><header><button aria-label="Next slide">›</button></header><p>item %d</p><nav>%s</nav>`, number, number, next)
	}))
	defer site.Close()

	session.function("open", map[string]any{"url": site.URL + "/list"}, false)

	pages := session.code(`const items = []; do { items.push((await bf.find({ text: "item" })).matches[0]); } while ((await bf.next()).found); return items.join(",")`, false)
	if pages != "item 1,item 2,item 3" {
		t.Errorf("paging read %s", pages)
	}

	// The next page's server takes longer than the half second of quiet an action waits for: next
	// waits for that page, so what reads next reads it.
	session.function("open", map[string]any{"url": site.URL + "/slow"}, false)

	slow := session.code(`const step = await bf.next(); return [step.title, (await bf.find({ text: "slow item" })).matches.join()]`, false)
	if slow != `["Slow 2","slow item 2"]` {
		t.Errorf("a slow next page read %s", slow)
	}

	session.function("open", map[string]any{"url": site.URL + "/more"}, false)

	more := session.code(`const added = []; let step; while ((step = await bf.next()).found) added.push(step.label + ":" + step.changed.join("|")); return added.join(",")`, false)
	if more != "Load more:row 2,Load more:row 3,Load more:row 4" {
		t.Errorf("loading more read %s", more)
	}
}

// At a person's pace, next looks the page over before going on (timing.look_ms), and a page a click
// loaded counts toward the site's gap like one open loaded. Run with BF_CDP_TEST=1.
func TestNextPacedInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)
	session.function("settings", map[string]any{"timing": map[string]any{"pace": 1, "look_ms": []int{6000, 6000}}, "site_gap_ms": []int{2500, 2500}}, false)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			fmt.Fprint(w, `<!doctype html><title>Other</title><p>other</p>`)
			return
		}

		fmt.Fprint(w, `<!doctype html><title>List</title><ul id="list"><li>row 1</li></ul><a href="/other">Other</a>
<button onclick="list.insertAdjacentHTML('beforeend', '<li>row ' + (Date.now() - performance.timing.domContentLoadedEventEnd) + '</li>')">Load more</button>`)
	}))
	defer site.Close()

	session.function("open", map[string]any{"url": site.URL}, false)

	looked := session.code(`return (await bf.next()).changed.join()`, false)

	waited, err := strconv.Atoi(strings.TrimPrefix(looked, "row "))
	if err != nil || waited < 6000 {
		t.Errorf("next clicked %s after the page loaded, want 6000 ms or more", looked)
	}

	snap := session.code(`return bf.snapshot()`, false)

	session.function("click", map[string]any{"ref": refOf(t, snap, "Other")}, false)

	opened := time.Now()

	session.function("open", map[string]any{"url": site.URL + "/other"}, false)

	if elapsed := time.Since(opened); elapsed < 2*time.Second {
		t.Errorf("open after a click that loaded a page on the site took %s, want the site's gap", elapsed)
	}
}

// At a person's pace, a program that clicks in a loop looks over what each click showed before the
// next (timing.look_ms), and a click on a link waits out the site's gap like open. Run with
// BF_CDP_TEST=1.
func TestClickPacedInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)
	session.function("settings", map[string]any{"timing": map[string]any{"pace": 1, "look_ms": []int{3000, 3000}}, "site_gap_ms": []int{4000, 4000}}, false)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			fmt.Fprint(w, `<!doctype html><title>Other</title><p>other</p>`)
			return
		}

		fmt.Fprint(w, `<!doctype html><title>List</title><ul id="list"></ul><a href="/other">Other</a>
<button id="more" onclick="const now = Date.now(); list.insertAdjacentHTML('beforeend', '<li>after ' + (now - (window.last || performance.timing.domContentLoadedEventEnd)) + '</li>'); window.last = now">Load more</button>`)
	}))
	defer site.Close()

	session.function("open", map[string]any{"url": site.URL}, false)
	snap := session.code(`return bf.snapshot()`, false)
	more := refOf(t, snap, "button: Load more")

	gaps := session.code(`const gaps = []; for (let i = 0; i < 3; i++) gaps.push((await bf.click({ ref: "`+more+`" })).changed.join()); return gaps.join()`, false)
	for _, gap := range strings.Split(gaps, ",") {
		if waited, err := strconv.Atoi(strings.TrimPrefix(gap, "after ")); err != nil || waited < 3000 {
			t.Errorf("clicks in a loop came %s apart, want 3000 ms or more", gaps)
			break
		}
	}

	session.function("open", map[string]any{"url": site.URL}, false)
	snap = session.code(`return bf.snapshot()`, false)
	link := refOf(t, snap, "Other")
	clicked := time.Now()

	session.function("click", map[string]any{"ref": link}, false)

	if elapsed := time.Since(clicked); elapsed < 3500*time.Millisecond {
		t.Errorf("a click on a link right after open took %s, want the site's gap", elapsed)
	}
}

// At a person's pace, a program that scrolls in a loop skims each screen first (timing.skim_ms). Run
// with BF_CDP_TEST=1.
func TestScrollPacedInChrome(t *testing.T) {
	t.Parallel()

	session, _ := start(t)
	session.function("settings", map[string]any{"timing": map[string]any{"pace": 1, "skim_ms": []int{2500, 2500}}}, false)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Long</title><div style="height:20000px">long</div>`)
	}))
	defer site.Close()

	session.function("open", map[string]any{"url": site.URL}, false)

	scrolled := time.Now()

	session.code(`for (let i = 0; i < 3; i++) await bf.scroll({ dy: 500 }); return 1`, false)

	if elapsed := time.Since(scrolled); elapsed < 5*time.Second {
		t.Errorf("three scrolls took %s, want two skims of 2.5 s or more", elapsed)
	}
}
