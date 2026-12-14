package page

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/singh-pk/browserfriend/browser/browsertest"
)

// feeds serves lists that load as they scroll, 200 posts long, with @quillon's post at number 148:
// /feed adds 20 posts at a time when the page nears its bottom, /slow does too, 1.2 s after; /box is
// the feed in a scrolling box of its own; /virtual keeps only the 30 posts around the view in the
// page, as virtualised lists do.
func feeds(t *testing.T) string {
	t.Helper()

	post := `const post = i => '<article style="height:60px">@' + (i === 147 ? 'quillon' : 'user' + i) + ' Post number ' + (i + 1) + ' · ' + ((i * 29) % 300) + ' likes</article>';`
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed", "/slow":
			delay := map[string]int{"/feed": 100, "/slow": 1200}[r.URL.Path]
			fmt.Fprintf(w, `<!doctype html><h1>Feed</h1><div id="posts"></div><p id="end">Loading</p><script>%s
let n = 0, busy = false;
function more() { if (busy || n >= 200) return; busy = true; setTimeout(() => { for (let i = 0; i < 20; i++) posts.insertAdjacentHTML('beforeend', post(n++)); end.textContent = n >= 200 ? 'No more posts' : 'Scroll for more'; busy = false; }, %d); }
more(); addEventListener('scroll', () => { if (innerHeight + scrollY > document.body.scrollHeight - 300) more(); });</script>`, post, delay)
		case "/box":
			fmt.Fprintf(w, `<!doctype html><body style="margin:0"><div id="box" style="height:400px;width:600px;overflow:auto"><div id="posts"></div></div><p>Below the box</p><script>%s
let n = 0; function more() { if (n >= 200) return; for (let i = 0; i < 20; i++) posts.insertAdjacentHTML('beforeend', post(n++)); }
more(); box.addEventListener('scroll', () => { if (box.scrollTop + box.clientHeight > box.scrollHeight - 200) setTimeout(more, 100); });</script></body>`, post)
		case "/virtual":
			fmt.Fprintf(w, `<!doctype html><h1>Virtual</h1><div id="list" style="position:relative;height:12000px"></div><script>%s
function draw() { const first = Math.max(0, Math.floor(scrollY / 60) - 10); let html = ''; for (let i = first; i < Math.min(200, first + 30); i++) html += '<div style="position:absolute;top:' + (i * 60) + 'px">' + post(i) + '</div>'; list.innerHTML = html; }
draw(); addEventListener('scroll', draw);</script>`, post)
		}
	}))
	t.Cleanup(site.Close)

	return site.URL
}

// Find with scroll reads down each kind of endless list until @quillon's post shows, and says so when
// a post is not there at all. Run with BF_CDP_TEST=1.
func TestFindScrollsInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := feeds(t)

	for _, path := range []string{"/feed", "/slow", "/box", "/virtual"} {
		t.Run(strings.TrimPrefix(path, "/"), func(t *testing.T) {
			t.Parallel()

			ctx, tab := chromeTab(t)
			if err := tab.Open(ctx, site+path); err != nil {
				t.Fatal(err)
			}

			tab.Settle(ctx, 300e6)

			found, err := Find(ctx, tab, FindOptions{Text: "QUILLON", Scroll: true, Max: 60})
			if err != nil {
				t.Fatal(err)
			}

			if len(found.Matches) != 1 || !strings.Contains(found.Matches[0], "@quillon Post number 148 · 63 likes") || found.Scrolls == 0 {
				t.Fatalf("found %+v", found)
			}

			missing, err := Find(ctx, tab, FindOptions{Regex: `@nobody\b`, Scroll: true, Max: 60})
			if err != nil {
				t.Fatal(err)
			}

			if len(missing.Matches) != 0 || !missing.End {
				t.Errorf("for a post that is not there, found %+v", missing)
			}
		})
	}
}

// Scroll reports that the page grew while there was more to load, and the end once there is not.
// Run with BF_CDP_TEST=1.
func TestScrollReportsInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, feeds(t)+"/feed"); err != nil {
		t.Fatal(err)
	}

	tab.Settle(ctx, 300e6)

	grew, turns := false, 0

	for ; turns < 80; turns++ {
		scrolled, err := Scroll(ctx, tab, 700)
		if err != nil {
			t.Fatal(err)
		}

		grew = grew || scrolled.Grew
		if scrolled.End {
			break
		}

		if scrolled.Moved <= 0 && !scrolled.Grew {
			t.Fatalf("turn %d moved nothing and is not the end: %+v", turns, scrolled)
		}
	}

	if !grew || turns == 80 {
		t.Fatalf("grew %v, end after %d turns", grew, turns)
	}

	up, err := Scroll(ctx, tab, -600)
	if err != nil || up.Moved >= 0 || up.End {
		t.Errorf("scrolling up: %+v, %v", up, err)
	}
}

// Find without scroll matches what the page holds now, with lines around a match and a gap marked.
func TestMatching(t *testing.T) {
	t.Parallel()

	snapshot := Snapshot{Lines: [][]Part{{{Text: "one"}}, {{Text: "two"}}, {{Text: "three apples"}}, {{Text: "four"}}, {{Text: "five"}}, {{Text: "six apples"}}, {{Text: "seven"}}}}

	match, err := matcher("APPLES", "")
	if err != nil {
		t.Fatal(err)
	}

	got := strings.Join(matching(snapshot, match, 0, false), "|")
	if got != "three apples|…|six apples" {
		t.Errorf("around 0: %s", got)
	}

	if got := strings.Join(matching(snapshot, match, 1, false), "|"); got != "two|three apples|four|five|six apples|seven" {
		t.Errorf("around 1: %s", got)
	}

	// A long line comes back as what is around its hits, cut at spaces and never inside a control.
	filler := strings.Repeat("words of filler text ", 20)
	long := filler + "[Sign up](e3)[Cart](e4) the bridge reopened in 1987 " + filler + "a second bridge " + filler
	cut := excerpt(long, mustHits(t, "bridge", long))

	if !strings.Contains(cut, "[Sign up](e3)[Cart](e4) the bridge reopened in 1987") || !strings.Contains(cut, "a second bridge") ||
		strings.Count(cut, "…") != 3 || len(cut) > 2*(2*aroundHit+60) || strings.Contains(cut, "up](e3)") && !strings.Contains(cut, "[Sign up](e3)") {
		t.Errorf("excerpt: %s", cut)
	}

	if short := "the bridge"; excerpt(short, mustHits(t, "bridge", short)) != short {
		t.Error("a short line was cut")
	}

	for _, pair := range [][2]string{{"", ""}, {"a", "b"}, {"", "("}} {
		if _, err := matcher(pair[0], pair[1]); err == nil {
			t.Errorf("matcher(%q, %q) took it", pair[0], pair[1])
		}
	}
}

func mustHits(t *testing.T, text, line string) [][]int {
	t.Helper()

	match, err := matcher(text, "")
	if err != nil {
		t.Fatal(err)
	}

	return match(line)
}
