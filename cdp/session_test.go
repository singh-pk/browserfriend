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
	f := newFake(t, nil)
	for _, c := range []struct {
		where      Where
		background any
		newWindow  any
	}{{Background, true, nil}, {Front, false, nil}, {Window, nil, true}} {
		s, err := Open(context.Background(), f.ws, c.where, &Tabs{})
		if err != nil {
			t.Fatal(err)
		}
		ct := f.calls("Target.createTarget")
		p := ct[len(ct)-1].Params
		if p["background"] != c.background || p["newWindow"] != c.newWindow {
			t.Errorf("where %d: create params %v", c.where, p)
		}
		before := len(f.calls("Target.closeTarget"))
		s.Close()
		s.Close()
		if n := len(f.calls("Target.closeTarget")) - before; n != 1 {
			t.Errorf("where %d: %d closeTarget for two Close calls", c.where, n)
		}
		<-s.Browser.closed
	}
}

// Ending the context closes the session.
func TestSessionClosesWithItsContext(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	s, err := Open(ctx, f.ws, Front, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case <-s.Browser.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("session not closed when its context ended")
	}
	if n := len(f.calls("Target.closeTarget")); n != 1 {
		t.Errorf("%d closeTarget after cancel", n)
	}
	s.Close() // still safe
}

// A session that cannot open its tab, or reach the browser, fails and leaves no connection open.
func TestOpenFailureClosesConnection(t *testing.T) {
	t.Parallel()
	for _, where := range []Where{Front, Window} {
		f := newFake(t, refuse("Target.createTarget", "no targets"))
		if _, err := Open(context.Background(), f.ws, where, &Tabs{}); err == nil || !strings.Contains(err.Error(), "no targets") {
			t.Fatalf("where %d: %v", where, err)
		}
	}
	f := newFake(t, nil)
	f.srv.Close()
	if _, err := Open(ctxT(t), f.ws, Background, &Tabs{}); err == nil {
		t.Error("opened a session on a closed server")
	}
}
