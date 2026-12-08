package page

import (
	"context"
	"encoding/json"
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

// A snapshot as snapshot.js returns it reads as lines of text with each control in brackets: links
// without their role, and their target only when asked for.
func TestSnapshotText(t *testing.T) {
	t.Parallel()

	var snapshot Snapshot

	err := json.Unmarshal([]byte(`{"lines": [
		["Go ", {"ref": "e1", "role": "link", "name": "About", "href": "/about"}, " now"],
		[{"ref": "e2", "role": "textbox", "name": "Name", "value": "say \"hi\"", "state": "disabled"}],
		[{"ref": "e3", "role": "link", "name": "Bare"}]
	]}`), &snapshot)
	if err != nil {
		t.Fatal(err)
	}

	want := "Go [About](e1) now\n[textbox: Name = \"say \\\"hi\\\"\" (disabled)](e2)\n[Bare](e3)\n"
	if got := snapshot.Text(false); got != want {
		t.Errorf("Text(false) =\n%s\nwant\n%s", got, want)
	}

	if got := snapshot.Text(true); !strings.HasPrefix(got, "Go [About](e1 /about) now\n") || !strings.HasSuffix(got, "[Bare](e3)\n") {
		t.Errorf("Text(true) =\n%s", got)
	}
}

var update = flag.Bool("update", false, "rewrite testdata/*.golden from what the snapshot reads now")

// Each testdata/<name>.html, read in a real Chrome, gives testdata/<name>.golden: the viewport without
// links, then the whole page with them. Run with BF_CDP_TEST=1; -update rewrites the goldens.
func TestSnapshotGolden(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	ctx, tab := chromeTab(t)

	site := httptest.NewServer(http.FileServer(http.Dir("testdata")))
	defer site.Close()

	pages, err := filepath.Glob("testdata/*.html")
	if err != nil || len(pages) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}

	for _, file := range pages {
		name := strings.TrimSuffix(filepath.Base(file), ".html")
		t.Run(name, func(t *testing.T) {
			if err := tab.Open(ctx, site.URL+"/"+name+".html"); err != nil {
				t.Fatal(err)
			}

			if _, err := tab.WaitFor(ctx, `document.readyState === "complete"`); err != nil {
				t.Fatal(err)
			}

			// The server's port changes from run to run.
			got := strings.ReplaceAll(readBoth(ctx, t, tab), site.URL, "http://test")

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

	var builder strings.Builder

	for _, full := range []bool{false, true} {
		snapshot, err := TakeSnapshot(ctx, tab, full)
		if err != nil {
			t.Fatal(err)
		}

		fmt.Fprintf(&builder, "== full %v: url %s, title %q, captcha %v, more %v\n%s", full, snapshot.URL, snapshot.Title, snapshot.Captcha, snapshot.More, snapshot.Text(full))
	}

	return builder.String()
}
