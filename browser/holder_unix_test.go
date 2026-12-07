//go:build !windows

package browser

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A browser on the profile that does not answer is stopped, and holder sees it gone.
func TestStopProcess(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	h := fakeHolder(t, c.ProfileDir)
	if err := stopProcess(c, h.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if _, st := holder(c.ProfileDir); st != noHolder {
		t.Errorf("still held: %v", st)
	}
}

// This process never stops itself, and kill(0) and kill(-1) would reach its group or every process.
func TestStopProcessRefusesItself(t *testing.T) {
	t.Parallel()
	for _, pid := range []int{0, -1, os.Getpid()} {
		if err := stopProcess(tempConfig(t), pid); err == nil || !strings.Contains(err.Error(), "cannot be stopped") {
			t.Errorf("pid %d: %v", pid, err)
		}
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

// A browser that ignores SIGTERM is killed, after the 10 s it is given to close.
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

// kill ends a process at once.
func TestKill(t *testing.T) {
	t.Parallel()
	cmd := waiting(t, "trap '' TERM")
	kill(cmd.Process.Pid)
	if !waitFor(2*time.Second, func() bool { return !alive(t, cmd.Process.Pid) }) {
		t.Error("it still runs")
	}
}
