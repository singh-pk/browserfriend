package proc

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// standIn makes the test binary a stand-in browser: it waits for its stdin to close, its arguments
// whatever stand gave it.
const standIn = "PROC_TEST_STAND_IN"

func TestMain(m *testing.M) {
	if os.Getenv(standIn) != "" {
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}

	os.Exit(m.Run())
}

// stand starts a process of the test's own whose arguments name a profile, as a browser on it would.
func stand(t *testing.T, args ...string) int {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	command := exec.Command(executable, args...)

	command.Env = append(os.Environ(), standIn+"=1")

	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { stdin.Close(); command.Wait() })

	return command.Process.Pid
}

// Profiles whose paths only begin the same are told apart: "acct" and "acct 2" side by side, each
// argument read whole.
func TestOnTellsProfilesApart(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	account, account2 := filepath.Join(base, "acct"), filepath.Join(base, "acct 2")
	browser := stand(t, "--user-data-dir="+account, "--no-first-run")
	browser2 := stand(t, "--user-data-dir="+account2, "--no-first-run")
	helper := stand(t, "--type=renderer", "--crash-dir="+account+"/Crashpad")        // a helper naming a path inside it
	other := stand(t, "--user-data-dir="+filepath.Join(base, "other", base, "acct")) // a path ending with it

	if got := On(account); !slices.Contains(got, browser) || !slices.Contains(got, helper) || slices.Contains(got, browser2) || slices.Contains(got, other) {
		t.Errorf("On(acct) = %v, want %d and %d, not %d or %d", got, browser, helper, browser2, other)
	}

	if got := On(account2); !slices.Equal(got, []int{browser2}) {
		t.Errorf("On(acct 2) = %v, want [%d]", got, browser2)
	}

	args, alive, err := Args(browser2)
	if err != nil || !alive || !slices.Contains(args, "--user-data-dir="+account2) || slices.Contains(args, "--user-data-dir="+account) {
		t.Errorf("Args = %q %v %v", args, alive, err)
	}

	if _, alive, err := Args(2147483646); alive || err != nil {
		t.Errorf("a process that is gone: %v %v", alive, err)
	}

	if On("") != nil {
		t.Error("an empty folder names every process")
	}
}

func TestNames(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		argument string
		want     bool
	}{
		{"--user-data-dir=/p/acct", true},
		{"--user-data-dir=/p/acct/", true},
		{"--crash-dir=/p/acct/Crashpad", true},
		{"/p/acct", true},
		{"--user-data-dir=/p/acct 2", false},
		{"--user-data-dir=/other/p/acct", false},
		{"--user-data-dir=/other/p/acct/x", false},
		{"/other/p/acct", false},
		{"--x=--user-data-dir=/p/acct2", false},
		{"--user-data-dir=/p/acct-2", false},
		{"--other", false},
		{"a=/p/acct", false},
		{`--crash-dir=/p/acct\Crashpad`, runtime.GOOS == "windows"}, // a backslash separates only on Windows
	} {
		if got := names(test.argument, "/p/acct"); got != test.want {
			t.Errorf("names(%q) = %v", test.argument, got)
		}
	}
}
