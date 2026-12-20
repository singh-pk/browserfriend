package page

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/singh-pk/browserfriend/browser/browsertest"
)

// Select in a real Chrome: it types only the start of an option no other shares, so options that begin
// alike are told apart in a few keys; a dropdown that shows the option already gets none; an option
// no one has, or a ref that is not a dropdown, is an error. Run with BF_CDP_TEST=1.
func TestSelectInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<select id=country><option value="">Select…</option><option>United Arab Emirates</option>
<option>United Kingdom of Great Britain and Northern Ireland</option><option>United States of America</option><option>Uruguay</option></select>
<input id=name>
<script>document.addEventListener('keydown', e => document.body.dataset.keys = (document.body.dataset.keys || '') + e.key, true)</script>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	refFor := func(id string) string {
		var ref string
		if err := tab.Eval(ctx, "(() => { "+lib+"return pageTools.ref(document.getElementById('"+id+"')); })()", &ref); err != nil {
			t.Fatal(err)
		}

		return ref
	}

	// keys is what was typed since it was last asked, as the page heard it (the keys live in the DOM:
	// scripts here run in an isolated world).
	keys := func() string {
		var keys string
		if err := tab.Eval(ctx, "(() => { const keys = document.body.dataset.keys || ''; delete document.body.dataset.keys; return keys; })()", &keys); err != nil {
			t.Fatal(err)
		}

		return keys
	}

	country := refFor("country")

	got, err := Select(ctx, tab, country, "united kingdom")
	if err != nil || got != "United Kingdom of Great Britain and Northern Ireland" {
		t.Fatalf("Select by a start: %q, %v", got, err)
	}

	if typed := keys(); typed != "United K" {
		t.Errorf("typed %q, want only the start no other option shares", typed)
	}

	if got, err = Select(ctx, tab, country, "UNITED KINGDOM OF GREAT BRITAIN AND NORTHERN IRELAND"); err != nil || got != "United Kingdom of Great Britain and Northern Ireland" {
		t.Errorf("Select of the option it shows: %q, %v", got, err)
	}

	if typed := keys(); typed != "" {
		t.Errorf("typed %q into a dropdown that shows the option already", typed)
	}

	if got, err = Select(ctx, tab, country, "Uruguay"); err != nil || got != "Uruguay" {
		t.Errorf("Select Uruguay: %q, %v", got, err)
	}

	_, err = Select(ctx, tab, country, "Canada")

	none, ok := errors.AsType[*NoOptionError](err)
	if !ok || !slices.Contains(none.Options, "United States of America") {
		t.Errorf("Select of an option it lacks: %v", err)
	}

	if _, err = Select(ctx, tab, refFor("name"), "Uruguay"); err == nil {
		t.Error("Select on a text field: no error")
	}
}
