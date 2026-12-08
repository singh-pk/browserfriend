package cdp

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A session opens its tab where asked, and closing it twice closes the tab once.
func TestSessionOpenAndClose(t *testing.T) {
	t.Parallel()

	if Background != 0 || Front != 1 || Window != 2 {
		t.Fatal("Where values changed")
	}

	fake := newFake(t, nil)

	for _, test := range []struct {
		where      Where
		background any
		newWindow  any
	}{{Background, true, nil}, {Front, false, nil}, {Window, nil, true}} {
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
		session.Close()

		if count := len(fake.calls("Target.closeTarget")) - before; count != 1 {
			t.Errorf("where %d: %d closeTarget for two Close calls", test.where, count)
		}

		<-session.Browser.closed
	}
}

// Ending the context closes the session.
func TestSessionClosesWithItsContext(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	ctx, cancel := context.WithCancel(context.Background())

	session, err := Open(ctx, fake.address, Front, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}

	cancel()

	select {
	case <-session.Browser.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("session not closed when its context ended")
	}

	if count := len(fake.calls("Target.closeTarget")); count != 1 {
		t.Errorf("%d closeTarget after cancel", count)
	}

	session.Close() // still safe
}

// A session that cannot open its tab, or reach the browser, fails and leaves no connection open.
func TestOpenFailureClosesConnection(t *testing.T) {
	t.Parallel()

	for _, where := range []Where{Front, Window} {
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
