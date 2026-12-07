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

// ClickRef in a real Chrome: a link below the fold is wheeled into view and clicked, and a ref whose
// element is gone is not. Run with BF_CDP_TEST=1.
func TestClickRefInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<div style="height:2500px"></div>
<a id="r" href="#" onclick="document.title='clicked:'+this.textContent;return false">second</a>`)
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
	var ref string
	if err := tab.Eval(ctx, "(() => { "+lib+"return PG.ref(document.getElementById('r')); })()", &ref); err != nil {
		t.Fatal(err)
	}
	d := Driver{T: tab}
	if ok, err := d.ClickRef(ctx, ref); err != nil || !ok {
		t.Fatalf("ClickRef = %v, %v", ok, err)
	}
	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "clicked:second" {
		t.Fatalf("title = %q, %v (the link below the fold was not clicked)", title, err)
	}
	if err := tab.Eval(ctx, "document.getElementById('r').remove()", nil); err != nil {
		t.Fatal(err)
	}
	if ok, err := d.ClickRef(ctx, ref); err != nil || ok {
		t.Fatalf("ClickRef on a removed element = %v, %v", ok, err)
	}
}
