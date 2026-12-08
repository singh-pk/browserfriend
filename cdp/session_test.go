package cdp

import (
	"context"
	"strings"
	"testing"
)

// A session opens its tab where asked, and closing it closes the tab and the connection.
func TestSessionOpenAndClose(t *testing.T) {
	t.Parallel()

	if Background != 0 || Front != 1 {
		t.Fatal("Where values changed")
	}

	fake := newFake(t, nil)

	for _, test := range []struct {
		where      Where
		background any
		newWindow  any
	}{{Background, true, nil}, {Front, false, nil}} {
		session, err := Open(context.Background(), fake.address, test.where, &Tabs{})
		if err != nil {
			t.Fatal(err)
		}

		create := fake.calls("Target.createTarget")

		params := create[len(create)-1].Params
		if params["background"] != test.background || params["newWindow"] != test.newWindow {
			t.Errorf("where %d: create params %v", test.where, params)
		}

		before := len(fake.calls("Target.closeTarget"))

		session.Close()

		if count := len(fake.calls("Target.closeTarget")) - before; count != 1 {
			t.Errorf("where %d: %d closeTarget", test.where, count)
		}

		<-session.browser.closed
	}
}

// A session that cannot open its tab, or reach the browser, fails and leaves no connection open.
func TestOpenFailureClosesConnection(t *testing.T) {
	t.Parallel()

	for _, where := range []Where{Background, Front} {
		fake := newFake(t, refuse("Target.createTarget", "no targets"))
		if _, err := Open(context.Background(), fake.address, where, &Tabs{}); err == nil || !strings.Contains(err.Error(), "no targets") {
			t.Fatalf("where %d: %v", where, err)
		}
	}

	fake := newFake(t, nil)
	fake.server.Close()

	if _, err := Open(testContext(t), fake.address, Background, &Tabs{}); err == nil {
		t.Error("opened a session on a closed server")
	}
}
