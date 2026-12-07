package page

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/cdp"
)

// ClickCSS in a real Chrome: a hidden match is not counted, and a link below the fold is wheeled into
// view and clicked. Run with BF_CDP_TEST=1.
func TestClickCSSInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<div style="height:2500px"></div><a class="r" style="display:none">hidden</a>
<a class="r" href="#" onclick="document.title='clicked:'+this.textContent;return false">second</a>
<a class="r" href="#" onclick="document.title='clicked:'+this.textContent;return false">third</a>
<a class="r" style="visibility:hidden">third</a>`)
	}))
	defer srv.Close()
	ws := browsertest.Throwaway(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, ws, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	b.SetTiming(cdp.Timing{Pace: 0.05, InputAckMs: 8000})
	defer b.Close()
	tab, err := b.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := tab.Navigate(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	d := Driver{T: tab}
	if ok, err := d.ClickCSS(ctx, "a.r", 2); err != nil || ok {
		t.Fatalf("only two a.r are visible: got %v, %v", ok, err)
	}
	if ok, err := d.ClickCSS(ctx, "a.r", 0); err != nil || !ok {
		t.Fatalf("ClickCSS = %v, %v", ok, err)
	}
	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "clicked:second" {
		t.Fatalf("title = %q, %v (the link below the fold was not clicked)", title, err)
	}
	if ok, err := d.ClickWhere(ctx, "a.r", "e => e.textContent === 'third' // a trailing comment must not end the script"); err != nil || !ok {
		t.Fatalf("ClickWhere = %v, %v", ok, err)
	}
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "clicked:third" {
		t.Fatalf("title = %q, %v (ClickWhere clicked the wrong link)", title, err)
	}
	if ok, err := d.ClickWhere(ctx, "a.r", `e => e.style.visibility === 'hidden'`); err != nil || ok {
		t.Fatalf("ClickWhere found a hidden match: %v, %v", ok, err)
	}
	// A caller filtering matches with Visible counts what ClickCSS counts.
	var n int
	if err := tab.Eval(ctx, "[...document.querySelectorAll('a.r')].filter("+Visible+").length", &n); err != nil || n != 2 {
		t.Fatalf("Visible counts %d, %v; want 2", n, err)
	}
}
