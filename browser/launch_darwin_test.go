package browser

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A browser in an app bundle starts through LaunchServices in the background; anything else starts
// directly.
func TestAppBundle(t *testing.T) {
	t.Parallel()

	for executable, want := range map[string]string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome":  "/Applications/Google Chrome.app",
		"/Users/me/Apps/Brave Browser.app/Contents/MacOS/Brave Browser": "/Users/me/Apps/Brave Browser.app",
		"/tmp/chrome-wrapper.sh": "",
	} {
		if got := appBundle(executable); got != want {
			t.Errorf("%s: %q, want %q", executable, got, want)
		}
	}
}

// The browser starts through LaunchServices in the background (-g, so it never becomes the active app)
// and as a new instance (-n, or open would hand the arguments to the person's everyday copy), with its
// stderr to a file (a pipe there keeps Chrome's crash reporter alive after it quits) and its arguments
// after --args.
func TestOpenArgs(t *testing.T) {
	t.Parallel()

	got := openArgs("/Applications/Google Chrome.app", "/p/browser-stderr.log", []string{"--remote-debugging-port=9333", "--user-data-dir=/p"})

	want := []string{"-g", "-n", "-a", "/Applications/Google Chrome.app", "--stderr", "/p/browser-stderr.log", "--args", "--remote-debugging-port=9333", "--user-data-dir=/p"}
	if !slices.Equal(got, want) {
		t.Errorf("open %q, want %q", got, want)
	}
}

// The browser's address is read from the stderr file open names, never from the last launch's file;
// open failing and a browser that never prints its address each give the person a message instead.
func TestOpenInBackground(t *testing.T) {
	t.Parallel()

	profile := filepath.Join(t.TempDir(), "profile")
	args := []string{"--remote-debugging-port=9333", "--user-data-dir=" + profile}
	file := filepath.Join(profile, stderrFile)

	const webSocket = "ws://127.0.0.1:9333/devtools/browser/abc"

	var got []string

	started := func(openArguments []string) ([]byte, error) {
		got = openArguments

		if _, err := os.Stat(file); err == nil {
			t.Error("the last launch's stderr file was not removed before open")
		}

		return nil, os.WriteFile(file, []byte("starting\nDevTools listening on "+webSocket+"\n"), 0o600)
	}

	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, []byte("DevTools listening on ws://127.0.0.1:1/devtools/browser/old\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if address, failure := openInBackground(started, "/A/Chrome.app", profile, args, 5*time.Second); address != webSocket || failure != "" {
		t.Fatalf("openInBackground = %q, %q", address, failure)
	}

	if !slices.Equal(got, openArgs("/A/Chrome.app", file, args)) {
		t.Errorf("open %q", got)
	}

	silent := func([]string) ([]byte, error) { return nil, nil }
	if _, failure := openInBackground(silent, "/A/Chrome.app", profile, args, 200*time.Millisecond); !strings.Contains(failure, "did not answer") || !strings.Contains(failure, file) {
		t.Errorf("a browser that printed nothing: %q", failure)
	}

	broken := func([]string) ([]byte, error) { return []byte("LSOpenURLs failed"), errors.New("exit status 1") }
	if _, failure := openInBackground(broken, "/A/Chrome.app", profile, args, time.Second); !strings.Contains(failure, "LSOpenURLs failed") {
		t.Errorf("open failing: %q", failure)
	}
}

// A last launch's stderr file that cannot be removed, or a profile under a file, stops the launch
// before open runs: the old address would be read.
func TestOpenInBackgroundCannotPrepare(t *testing.T) {
	t.Parallel()

	notAFolder := filepath.Join(t.TempDir(), "file")
	os.WriteFile(notAFolder, nil, 0o600)

	stuck := t.TempDir()
	os.MkdirAll(filepath.Join(stuck, stderrFile, "x"), 0o700) // a folder that is not empty

	for _, profile := range []string{filepath.Join(notAFolder, "profile"), stuck} {
		opened := false

		runOpen := func([]string) ([]byte, error) { opened = true; return nil, nil }
		if _, failure := openInBackground(runOpen, "/A/Chrome.app", profile, []string{"--user-data-dir=" + profile}, time.Second); !strings.HasPrefix(failure, "Could not start the browser: ") || opened {
			t.Errorf("%s: %q, open run %v", profile, failure, opened)
		}
	}
}

// An app bundle that is not there is reported by open itself: launch goes through LaunchServices for a
// bundle, and starts anything else directly.
func TestLaunchInBackground(t *testing.T) {
	t.Parallel()

	profile := filepath.Join(t.TempDir(), "profile")
	missing := filepath.Join(t.TempDir(), "No Such Browser.app")

	_, failure := launch(missing+"/Contents/MacOS/No Such Browser", profile, []string{"--user-data-dir=" + profile}, time.Second)
	if !strings.HasPrefix(failure, "Could not start the browser: ") {
		t.Errorf("a missing app bundle: %q", failure)
	}
}

// The debugging address comes from a whole "DevTools listening on" line of the browser's stderr file.
func TestDevToolsURLIn(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"\nDevTools listening on ws://127.0.0.1:9333/devtools/browser/0b6c\n":                 "ws://127.0.0.1:9333/devtools/browser/0b6c",
		"[1:2:WARNING] x\nDevTools listening on ws://127.0.0.1:9333/devtools/browser/a\nmore": "ws://127.0.0.1:9333/devtools/browser/a",
		"DevTools listening on ws://127.0.0.1:9333/devtools/brow":                             "",
		"DevTools listening on \n": "",
		"":                         "",
		"nothing here\n":           "",
		"DevTools listening on http://127.0.0.1:9333/x\n": "",
	} {
		if got := devToolsURLIn([]byte(input)); got != want {
			t.Errorf("devToolsURLIn(%q) = %q, want %q", input, got, want)
		}
	}
}
