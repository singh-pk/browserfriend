package browserfriend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestInFolders: a file is in a folder when it, followed through links, is inside it; a link in the
// folder to a file outside is not, nor is a folder whose name starts the same.
func TestInFolders(t *testing.T) {
	root := t.TempDir()
	allowed, other := filepath.Join(root, "cv"), filepath.Join(root, "cv-old")

	for _, folder := range []string{allowed, other, filepath.Join(allowed, "sub")} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	for _, file := range []string{filepath.Join(allowed, "sub", "cv.pdf"), filepath.Join(other, "secret.txt")} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Symlink(filepath.Join(other, "secret.txt"), filepath.Join(allowed, "link.txt")); err != nil {
		t.Skip("no symbolic links here:", err)
	}

	for file, want := range map[string]bool{
		filepath.Join(allowed, "sub", "cv.pdf"):              true,
		filepath.Join(allowed, "sub", "..", "sub", "cv.pdf"): true,
		filepath.Join(other, "secret.txt"):                   false,
		filepath.Join(allowed, "link.txt"):                   false,
		filepath.Join(allowed, "missing.pdf"):                false,
	} {
		if got := inFolders(file, []string{allowed}); got != want {
			t.Errorf("%s in %s: %v, want %v", file, allowed, got, want)
		}
	}
}

// TestMayUpload: any lets every file through, refuse none, folders only those inside them.
func TestMayUpload(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "cv.pdf")
	os.WriteFile(file, nil, 0o600)

	outside := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(outside, nil, 0o600)

	server := newServer(t, t.TempDir())

	for _, test := range []struct {
		mode  string
		files []string
		want  string
	}{
		{"any", []string{outside}, ""},
		{"refuse", []string{file}, "refuse uploads"},
		{"folders", []string{file}, ""},
		{"folders", []string{file, outside}, "not in a folder"},
	} {
		server.sessionSettings.Uploads, server.sessionSettings.UploadFolders = test.mode, []string{folder}

		err := server.mayUpload(test.files)
		if (test.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s %v: %v, want %q", test.mode, test.files, err, test.want)
		}
	}
}

// TestDownloads: with downloads allowed, a file a page sends is saved in the home's downloads folder
// under its own name, and the agent told where; refused, nothing is saved and the agent is told why.
func TestDownloads(t *testing.T) {
	pages := map[string]string{
		"shop.test/":            `<!doctype html><title>Shop</title><p><a href="/invoice.txt" download="invoice.txt">Invoice</a></p>`,
		"shop.test/invoice.txt": "total 10",
	}

	for _, mode := range []string{"allow", "refuse"} {
		t.Run(mode, func(t *testing.T) {
			test := startOn(t, "", map[string]any{"downloads": mode}, pages)
			saved := filepath.Join(test.server.options.Home, "downloads", "invoice.txt")

			test.code(`return bf.open({url: "http://shop.test:`+test.port+`/"})`, false)
			notes := test.code(`return bf.click({ref: "`+test.ref("Invoice")+`"})`, false) // the download may end during the click

			deadline := time.Now().Add(5 * time.Second)
			for !strings.Contains(notes, "invoice.txt") && time.Now().Before(deadline) {
				time.Sleep(200 * time.Millisecond)

				notes += test.code(`return 1`, false)
			}

			data, err := os.ReadFile(saved)

			switch mode {
			case "allow":
				has(t, "allowed", notes, "downloaded invoice.txt", saved)

				if string(data) != "total 10" {
					t.Errorf("saved %q (%v), want the invoice", data, err)
				}
			default:
				has(t, "refused", notes, "the settings refuse downloads")

				if err == nil {
					t.Error("a refused download was saved")
				}
			}
		})
	}
}

// TestAskEach: with sites.ask "each", a yes lets the next program's change through, and the change
// after that asks again.
func TestAskEach(t *testing.T) {
	test := startGuarded(t, "accept", "each")

	has(t, "first pay", test.pay(), "stopped a change", "for the next program only")
	has(t, "second pay", test.pay(), `"title":"Bank"`)
	has(t, "third pay", test.pay(), "stopped a change")

	if test.questions() != 2 {
		t.Errorf("asked %d times, want 2", test.questions())
	}
}

// TestTabsInOneWindow: with tabs.open "tab", open puts its tabs in one window, and an action on a tab
// another hides brings it to the front first, so it takes the input.
func TestTabsInOneWindow(t *testing.T) {
	test := startOn(t, "", map[string]any{"tabs": map[string]any{"open": "tab"}}, map[string]string{
		"shop.test/": `<!doctype html><title>Shop</title><label>Name <input id=n></label>`,
	})

	test.code(`bf.open({url: "http://shop.test:`+test.port+`/"}); return bf.open({url: "http://other.test:`+test.port+`/"})`, false)

	windows := map[string]int{}

	for _, id := range []string{"t1", "t2"} {
		var window struct {
			WindowID int `json:"windowId"`
		}
		if err := test.server.connection.Call(t.Context(), "Browser.getWindowForTarget", map[string]any{"targetId": test.server.targetIDs[id]}, &window); err != nil {
			t.Fatal(err)
		}

		windows[id] = window.WindowID
	}

	if windows["t1"] != windows["t2"] {
		t.Errorf("windows %v, want one", windows)
	}

	t.Log(test.code(`return bf.query({tab: "t1", js: "return document.visibilityState"})`, false))

	name := refOf(t, test.code(`return bf.snapshot({tab: "t1"})`, false), "textbox: Name")
	test.code(`return bf.type({tab: "t1", ref: "`+name+`", text: "Ana"})`, false)
	has(t, "typed into t1", test.code(`return bf.query({tab: "t1", js: "return n.value + ' ' + document.visibilityState"})`, false), "Ana visible")
}
