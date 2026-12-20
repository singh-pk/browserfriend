package browser

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

// Start reuses the session's browser, records it as the person's, and opens each address in a tab in
// front; with none, a new tab page.
func TestStart(t *testing.T) {
	t.Parallel()

	fake := newFakeBrowser(t)
	config := fake.config(temporaryConfig(t))
	recordSession(config, record{webSocket: fake.webSocket, console: true})

	if err := Start(config, []string{"https://example.com/", "https://example.org/"}); err != nil {
		t.Fatal(err)
	}

	if session := readSession(config); !session.person || !session.console {
		t.Errorf("recorded %+v: want the person's, still with its console log", session)
	}

	if err := Start(config, nil); err != nil {
		t.Fatal(err)
	}

	var opened []string
	for _, params := range fake.paramsOf("Target.createTarget") {
		opened = append(opened, params["url"].(string))
	}

	if want := []string{"https://example.com/", "https://example.org/", "chrome://newtab/"}; !slices.Equal(opened, want) || len(fake.paramsOf("Target.activateTarget")) != 3 {
		t.Errorf("opened %v, shown %d", opened, len(fake.paramsOf("Target.activateTarget")))
	}
}

// Finish closes the process's tabs, then the browser only when Ensure started it and no page is left
// for the person: not one the person asked for, not one with the person's page or a parked tab open.
// A tab still listed as it closes, or a blank page, holds nothing for the person.
func TestFinish(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		person bool
		page   string // a page that was open before the process's tabs
		park   bool
		closed bool
	}{
		{"only the process's tabs", false, "", false, true},
		{"a blank page left", false, "about:blank", false, true},
		{"the person's page", false, "https://example.com/", false, false},
		{"a parked tab", false, "", true, false},
		{"started by the person", true, "", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := newFakeBrowser(t)
			config := fake.config(temporaryConfig(t))
			recordSession(config, record{webSocket: fake.webSocket, person: test.person})

			if test.page != "" {
				fake.set(func() { fake.pages = map[string]string{"P": test.page} })
			}

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			connection, err := cdp.Connect(ctx, fake.webSocket, &cdp.Tabs{})
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()

			tab, err := connection.NewTab(ctx, true)
			if err != nil {
				t.Fatal(err)
			}

			if test.park { // handed to the person on a page of its own, such as a sign-in
				fake.set(func() { fake.pages[string(tab.TargetID)] = "https://example.com/sign-in" })
				connection.Park(ctx, tab.TargetID)
			}

			closed, err := Finish(ctx, config, connection)
			if err != nil || closed != test.closed || fake.called("Browser.close") != test.closed {
				t.Errorf("closed %v (Browser.close %v), want %v: %v", closed, fake.called("Browser.close"), test.closed, err)
			}

			if closedTabs := len(fake.paramsOf("Target.closeTarget")); closedTabs != map[bool]int{false: 1, true: 0}[test.park] {
				t.Errorf("closed %d tabs", closedTabs)
			}
		})
	}
}

// Finish leaves another browser on the port alone, and its tabs: the process opened none there.
func TestFinishAnotherBrowser(t *testing.T) {
	t.Parallel()

	fake := newFakeBrowser(t)
	config := fake.config(temporaryConfig(t))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	connection, err := cdp.Connect(ctx, fake.webSocket, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()

	if closed, err := Finish(ctx, config, connection); closed || err != nil || fake.called("Browser.close") {
		t.Errorf("closed %v: %v", closed, err)
	}
}

// CloseIfUnused closes no tab: it closes the browser only when Ensure started it and no page is open,
// blank ones aside. Unused says whether it would.
func TestCloseIfUnused(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		person bool
		page   string
		closed bool
	}{
		{"no page", false, "", true},
		{"a blank page", false, "chrome://newtab/", true},
		{"a page open", false, "https://example.com/", false},
		{"started by the person", true, "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := newFakeBrowser(t)
			config := fake.config(temporaryConfig(t))
			recordSession(config, record{webSocket: fake.webSocket, person: test.person})

			if test.page != "" {
				fake.set(func() { fake.pages = map[string]string{"P": test.page} })
			}

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			connection, err := cdp.Connect(ctx, fake.webSocket, &cdp.Tabs{})
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()

			if unused, err := Unused(ctx, config, connection); unused != test.closed || err != nil || fake.called("Browser.close") {
				t.Fatalf("unused %v, want %v: %v", unused, test.closed, err)
			}

			closed, err := CloseIfUnused(ctx, config, connection)
			if err != nil || closed != test.closed || fake.called("Browser.close") != test.closed {
				t.Errorf("closed %v (Browser.close %v), want %v: %v", closed, fake.called("Browser.close"), test.closed, err)
			}

			if fake.called("Target.closeTarget") {
				t.Error("closed a tab")
			}
		})
	}
}
