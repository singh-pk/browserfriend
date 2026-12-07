package browser

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

func TestJudgeSigns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		raw      string
		ok       bool
		problems int
	}{
		{"a normal browser", `{"ua":"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36","wd":false,"plugins":5,"langs":["en-US","en"],"chrome":true}`, true, 0},
		{"an automated headless browser", `{"ua":"Mozilla/5.0 HeadlessChrome/142.0.0.0","wd":true,"plugins":0,"langs":[],"chrome":false}`, false, 4},
		{"no languages", `{"ua":"Chrome","wd":false,"plugins":3,"langs":[],"chrome":true}`, false, 1},
	} {
		got, err := judgeSigns(c.raw)
		if err != nil || got.OK != c.ok || len(got.Problems) != c.problems {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
	bot, _ := judgeSigns(`{"ua":"HeadlessChrome","wd":true}`)
	if !bot.Webdriver || !bot.Headless {
		t.Errorf("automation signs not read: %+v", bot)
	}
	if _, err := judgeSigns("{"); err == nil {
		t.Error("bad JSON accepted")
	}
	langs, _ := judgeSigns(`{"ua":"Chrome","wd":false,"plugins":3,"langs":[],"chrome":true}`)
	if !strings.Contains(langs.Problems[0], "languages") {
		t.Errorf("empty languages: %+v", langs)
	}
}

func TestCheckAt(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	watched := "false"
	f.set(func() {
		f.evals = func(expr string) any {
			if strings.Contains(expr, "prepareStackTrace") {
				return watched
			}
			return `{"ua":"Mozilla/5.0 (Macintosh) Chrome/142.0.0.0 Safari/537.36","wd":false,"plugins":5,"langs":["en-US"],"chrome":true}`
		}
	})

	c, err := CheckAt(context.Background(), f.ws, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	if !c.OK || c.RuntimeWatched || c.Plugins != 5 || strings.Contains(c.Note, "runtimeEnableLeak") {
		t.Errorf("clean browser: %+v", c)
	}
	m := strings.Join(f.methodsCalled(), " ")
	if !strings.Contains(m, "Target.createTarget") || !strings.Contains(m, "Target.closeTarget") || strings.Contains(m, "Runtime.enable") {
		t.Errorf("protocol use: %s", m)
	}

	f.set(func() { watched = "true" })
	c, err = CheckAt(context.Background(), f.ws, &cdp.Tabs{})
	if err != nil || !c.RuntimeWatched || !strings.HasPrefix(c.Note, "Another DevTools client") {
		t.Errorf("watched tab: %+v %v", c, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := CheckAt(ctx, f.ws, &cdp.Tabs{}); err == nil {
		t.Error("a context that ends during the wait must fail the check")
	}

	if _, err := CheckAt(context.Background(), "ws://127.0.0.1:"+strconv.Itoa(closedPort(t))+"/devtools/browser/x", &cdp.Tabs{}); err == nil {
		t.Error("no browser must fail")
	}
}

// Signs that cannot be read, or a probe that does not run, fail the check instead of passing it.
func TestCheckAtUnreadable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		evals func(expr string) any
	}{
		{"signs not JSON", func(string) any { return "not json" }},
		{"signs not read", func(string) any { return nil }},
		{"probe does not run", func(expr string) any {
			if strings.Contains(expr, "prepareStackTrace") {
				return nil
			}
			return `{"ua":"Chrome","wd":false,"plugins":5,"langs":["en"],"chrome":true}`
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeBrowser(t)
			f.set(func() { f.evals = c.evals })
			if _, err := CheckAt(context.Background(), f.ws, &cdp.Tabs{}); err == nil {
				t.Error("passed")
			}
		})
	}
}
