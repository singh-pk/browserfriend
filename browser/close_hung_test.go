//go:build !windows

package browser

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/chromeproc"
)

// quietConfig is a test config on a port where nothing answers.
func quietConfig(t *testing.T) Config {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := tempConfig(t)
	c.Port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	return c
}

// fakeProcess starts a process that waits, with args naming the profile in dir; Cleanup ends it.
func fakeProcess(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	return waiting(t, ":", append([]string{"--user-data-dir=" + dir}, args...)...)
}

// waiting starts /bin/sh with args, running setup and then waiting on its stdin, held open until
// Cleanup. It returns once setup has run.
func waiting(t *testing.T, setup string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("/bin/sh", append([]string{"-c", setup + "; echo ready; read x", "sh"}, args...)...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("the fake process did not start: %q %v", line, err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	t.Cleanup(func() { cmd.Process.Signal(syscall.SIGKILL); stdin.Close(); <-done })
	return cmd
}

// alive reports whether pid runs (a zombie counts as gone).
func alive(t *testing.T, pid int) bool {
	t.Helper()
	_, a, err := chromeproc.Args(pid)
	if err != nil {
		t.Skip("no process table:", err)
	}
	return a
}

// A browser that holds the profile but does not answer is ended, not reported closed while it runs.
func TestCloseStopsAHungBrowser(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	h := fakeHolder(t, c.ProfileDir)
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if waitFor(2*time.Second, func() bool { return !alive(t, h.Process.Pid) }) == false {
		t.Error("the hung browser still runs")
	}
	if _, st := holder(c.ProfileDir); st != noHolder {
		t.Error("the profile is still held")
	}
}

// A browser that answers but does not close when asked is ended as a process when it holds the
// profile, and reported when nothing does.
func TestCloseEndsOneThatWillNotClose(t *testing.T) {
	t.Parallel()
	t.Run("holds the profile", func(t *testing.T) {
		t.Parallel()
		f := newFakeBrowser(t)
		f.hung = true
		c := f.config(tempConfig(t))
		recordSession(c, f.ws, false)
		h := fakeHolder(t, c.ProfileDir)
		if err := Close(c); err != nil {
			t.Fatal(err)
		}
		if !f.called("Browser.close") {
			t.Error("not asked to close first")
		}
		if alive(t, h.Process.Pid) {
			t.Error("the browser still runs")
		}
	})
	t.Run("holds nothing", func(t *testing.T) {
		t.Parallel()
		f := newFakeBrowser(t)
		f.hung = true
		c := f.config(tempConfig(t))
		recordSession(c, f.ws, false)
		if err := Close(c); err == nil || !strings.Contains(err.Error(), "did not close") {
			t.Fatalf("got %v", err)
		}
	})
}

// Helpers a gone browser left on the profile are ended; helpers on another profile, or on one inside
// this folder, are not.
func TestCloseEndsLeftHelpers(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	helper := fakeProcess(t, c.ProfileDir, "--type=renderer")
	other := fakeProcess(t, c.ProfileDir+" 2", "--type=renderer")
	inner := waiting(t, ":", "--type=renderer", "--user-data-dir="+c.ProfileDir+"/inner")
	if got := helpersOn(c.ProfileDir); !slices.Equal(got, []int{helper.Process.Pid}) {
		t.Fatalf("helpers on the profile: %v, want only %d", got, helper.Process.Pid)
	}
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if alive(t, helper.Process.Pid) {
		t.Error("the left helper still runs")
	}
	if !alive(t, other.Process.Pid) {
		t.Error("a helper on another profile was ended")
	}
	if !alive(t, inner.Process.Pid) {
		t.Error("a helper on a profile inside this folder was ended")
	}
}

// A browser starting on the profile (before it takes the lock) and its first helpers are left alone.
func TestCloseLeavesAStartingBrowser(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	starting := fakeProcess(t, c.ProfileDir)
	zygote := fakeProcess(t, c.ProfileDir, "--type=zygote")
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if !alive(t, starting.Process.Pid) || !alive(t, zygote.Process.Pid) {
		t.Error("a starting browser was broken")
	}
}

// A hung browser whose lock names the computer's old host name (macOS renames it with the network) is
// still this profile's browser: it is ended, not reported closed or refused.
func TestCloseStopsAHungBrowserAfterARename(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	h := fakeProcess(t, c.ProfileDir)
	helper := fakeProcess(t, c.ProfileDir, "--type=renderer")
	os.MkdirAll(c.ProfileDir, 0o755)
	if err := os.Symlink("old-host-name-"+strconv.Itoa(h.Process.Pid), filepath.Join(c.ProfileDir, "SingletonLock")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if alive(t, h.Process.Pid) || alive(t, helper.Process.Pid) {
		t.Error("a process is left on the profile")
	}
}

// A profile whose lock names a live process that was not started on it cannot be checked: Close says
// so instead of reporting it closed, and ends nothing on it.
func TestCloseRefusesAnUncheckableHolder(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	other := waiting(t, ":")
	helper := fakeProcess(t, c.ProfileDir, "--type=renderer")
	lockTo(t, c.ProfileDir, other.Process.Pid)
	if err := Close(c); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Fatalf("got %v", err)
	}
	if !alive(t, other.Process.Pid) || !alive(t, helper.Process.Pid) {
		t.Error("a process was ended")
	}
}

// stopProcess ends a helper that outlives the browser, soon after the browser goes.
func TestStopProcessEndsHelpersLeftBehind(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	h := fakeHolder(t, c.ProfileDir)
	helper := fakeProcess(t, c.ProfileDir, "--type=gpu-process")
	start := time.Now()
	if err := stopProcess(c, h.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if alive(t, h.Process.Pid) || alive(t, helper.Process.Pid) {
		t.Error("a process is left on the profile")
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("took %s", d)
	}
}

// A browser that ignores SIGTERM is killed.
func TestStopProcessKillsOneThatIgnoresTerm(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	cmd := waiting(t, "trap '' TERM", "--user-data-dir="+c.ProfileDir)
	start := time.Now()
	lockTo(t, c.ProfileDir, cmd.Process.Pid)
	if err := stopProcess(c, cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if alive(t, cmd.Process.Pid) {
		t.Error("it still runs")
	}
	if d := time.Since(start); d < 10*time.Second {
		t.Errorf("killed after %s, before the 10s it is given to close", d)
	}
}

func TestIsHelper(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"chrome", "--type=renderer", "--user-data-dir=/p"}, true},
		{[]string{"chrome", "--user-data-dir=/p"}, false},
		{[]string{"chrome", "--user-data-dir=/p/--type=x"}, false},
		{[]string{"chrome", "--typed"}, false},
	} {
		if got := isHelper(tc.args); got != tc.want {
			t.Errorf("isHelper(%q) = %v", tc.args, got)
		}
	}
}
