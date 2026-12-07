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
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), standIn+"=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdin.Close(); cmd.Wait() })
	return cmd.Process.Pid
}

// Profiles whose paths only begin the same are told apart: "acct" and "acct 2" side by side, each
// argument read whole.
func TestOnTellsProfilesApart(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	acct, acct2 := filepath.Join(base, "acct"), filepath.Join(base, "acct 2")
	p1 := stand(t, "--user-data-dir="+acct, "--no-first-run")
	p2 := stand(t, "--user-data-dir="+acct2, "--no-first-run")
	p3 := stand(t, "--type=renderer", "--crash-dir="+acct+"/Crashpad")            // a helper naming a path inside it
	p4 := stand(t, "--user-data-dir="+filepath.Join(base, "other", base, "acct")) // a path ending with it
	if got := On(acct); !slices.Contains(got, p1) || !slices.Contains(got, p3) || slices.Contains(got, p2) || slices.Contains(got, p4) {
		t.Errorf("On(acct) = %v, want %d and %d, not %d or %d", got, p1, p3, p2, p4)
	}
	if got := On(acct2); !slices.Equal(got, []int{p2}) {
		t.Errorf("On(acct 2) = %v, want [%d]", got, p2)
	}
	args, alive, err := Args(p2)
	if err != nil || !alive || !HasArg(args, "--user-data-dir="+acct2) || HasArg(args, "--user-data-dir="+acct) {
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
	for _, c := range []struct {
		arg  string
		want bool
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
		if got := names(c.arg, "/p/acct"); got != c.want {
			t.Errorf("names(%q) = %v", c.arg, got)
		}
	}
}
