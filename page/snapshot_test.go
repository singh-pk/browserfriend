package page

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/cdp"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden from what the snapshot reads now")

// Each testdata/<name>.html, read in a real Chrome, gives testdata/<name>.golden: the viewport without
// links, then the whole page with them. Run with BF_CDP_TEST=1; -update rewrites the goldens.
func TestSnapshotGolden(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	ctx, tab := chromeTab(t)
	srv := httptest.NewServer(http.FileServer(http.Dir("testdata")))
	defer srv.Close()

	pages, err := filepath.Glob("testdata/*.html")
	if err != nil || len(pages) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, p := range pages {
		name := strings.TrimSuffix(filepath.Base(p), ".html")
		t.Run(name, func(t *testing.T) {
			if err := tab.Navigate(ctx, srv.URL+"/"+name+".html"); err != nil {
				t.Fatal(err)
			}
			// The server's port changes from run to run.
			got := strings.ReplaceAll(readBoth(ctx, t, tab), srv.URL, "http://test")

			golden := filepath.Join("testdata", name+".golden")
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("%s differs (rerun with -update if the change is meant):\n--- got\n%s--- want\n%s", golden, got, want)
			}
		})
	}
}

// readBoth is the page in the tab read the two ways a model asks for it: the viewport, then all of it.
func readBoth(ctx context.Context, t *testing.T, tab *cdp.Tab) string {
	t.Helper()
	var b strings.Builder
	for _, full := range []bool{false, true} {
		s, err := TakeSnapshot(ctx, tab, full)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "== full %v: url %s, title %q, captcha %v, more %v\n%s", full, s.URL, s.Title, s.Captcha, s.More, s.Text(full))
	}
	return b.String()
}
