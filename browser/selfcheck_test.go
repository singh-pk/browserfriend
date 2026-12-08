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

	for _, test := range []struct {
		name     string
		raw      string
		ok       bool
		problems int
	}{
		{"a normal browser", `{"ua":"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36","wd":false,"plugins":5,"langs":["en-US","en"],"chrome":true}`, true, 0},
		{"an automated headless browser", `{"ua":"Mozilla/5.0 HeadlessChrome/142.0.0.0","wd":true,"plugins":0,"langs":[],"chrome":false}`, false, 4},
		{"no languages", `{"ua":"Chrome","wd":false,"plugins":3,"langs":[],"chrome":true}`, false, 1},
	} {
		got, err := judgeSigns(test.raw)
		if err != nil || got.OK != test.ok || len(got.Problems) != test.problems {
			t.Errorf("%s: %+v %v", test.name, got, err)
		}
	}

	bot, _ := judgeSigns(`{"ua":"HeadlessChrome","wd":true}`)
	if !bot.Webdriver || !bot.Headless {
		t.Errorf("automation signs not read: %+v", bot)
	}

	if _, err := judgeSigns("{"); err == nil {
		t.Error("bad JSON accepted")
	}

	languages, _ := judgeSigns(`{"ua":"Chrome","wd":false,"plugins":3,"langs":[],"chrome":true}`)
	if !strings.Contains(languages.Problems[0], "languages") {
		t.Errorf("empty languages: %+v", languages)
	}
}

func TestCheckAt(t *testing.T) {
	t.Parallel()
	fake := newFakeBrowser(t)
	watched := "false"

	fake.set(func() {
		fake.evaluate = func(expression string) any {
			if strings.Contains(expression, "prepareStackTrace") {
				return watched
			}

			return `{"ua":"Mozilla/5.0 (Macintosh) Chrome/142.0.0.0 Safari/537.36","wd":false,"plugins":5,"langs":["en-US"],"chrome":true}`
		}
	})

	check, err := CheckAt(context.Background(), fake.webSocket, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}

	if !check.OK || check.RuntimeWatched || check.Plugins != 5 || strings.Contains(check.Note, "runtimeEnableLeak") {
		t.Errorf("clean browser: %+v", check)
	}

	methods := strings.Join(fake.methodsCalled(), " ")
	if !strings.Contains(methods, "Target.createTarget") || !strings.Contains(methods, "Target.closeTarget") || strings.Contains(methods, "Runtime.enable") {
		t.Errorf("protocol use: %s", methods)
	}

	fake.set(func() { watched = "true" })

	check, err = CheckAt(context.Background(), fake.webSocket, &cdp.Tabs{})
	if err != nil || !check.RuntimeWatched || !strings.HasPrefix(check.Note, "Another DevTools client") {
		t.Errorf("watched tab: %+v %v", check, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	if _, err := CheckAt(ctx, fake.webSocket, &cdp.Tabs{}); err == nil {
		t.Error("a context that ends during the wait must fail the check")
	}

	if _, err := CheckAt(context.Background(), "ws://127.0.0.1:"+strconv.Itoa(closedPort(t))+"/devtools/browser/x", &cdp.Tabs{}); err == nil {
		t.Error("no browser must fail")
	}
}

// Signs that cannot be read, or a probe that does not run, fail the check instead of passing it.
func TestCheckAtUnreadable(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name     string
		evaluate func(expression string) any
	}{
		{"signs not JSON", func(string) any { return "not json" }},
		{"signs not read", func(string) any { return nil }},
		{"probe does not run", func(expression string) any {
			if strings.Contains(expression, "prepareStackTrace") {
				return nil
			}

			return `{"ua":"Chrome","wd":false,"plugins":5,"langs":["en"],"chrome":true}`
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := newFakeBrowser(t)
			fake.set(func() { fake.evaluate = test.evaluate })

			if _, err := CheckAt(context.Background(), fake.webSocket, &cdp.Tabs{}); err == nil {
				t.Error("passed")
			}
		})
	}
}
