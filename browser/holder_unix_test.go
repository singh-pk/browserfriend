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

	config := quietConfig(t)

	hung := fakeHolder(t, config.ProfileDir)
	if err := stopProcess(config, hung.Process.Pid); err != nil {
		t.Fatal(err)
	}

	if _, held := holder(config.ProfileDir); held != noHolder {
		t.Errorf("still held: %v", held)
	}
}

// This process never stops itself, and kill(0) and kill(-1) would reach its group or every process.
func TestStopProcessRefusesItself(t *testing.T) {
	t.Parallel()

	for _, pid := range []int{0, -1, os.Getpid()} {
		if err := stopProcess(temporaryConfig(t), pid); err == nil || !strings.Contains(err.Error(), "cannot be stopped") {
			t.Errorf("pid %d: %v", pid, err)
		}
	}
}

// stopProcess ends a helper that outlives the browser, soon after the browser goes.
func TestStopProcessEndsHelpersLeftBehind(t *testing.T) {
	t.Parallel()

	config := quietConfig(t)
	hung := fakeHolder(t, config.ProfileDir)
	helper := fakeProcess(t, config.ProfileDir, "--type=gpu-process")
	start := time.Now()

	if err := stopProcess(config, hung.Process.Pid); err != nil {
		t.Fatal(err)
	}

	if alive(t, hung.Process.Pid) || alive(t, helper.Process.Pid) {
		t.Error("a process is left on the profile")
	}

	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("took %s", took)
	}
}

// A browser that ignores SIGTERM is killed, after the 10 s it is given to close.
func TestStopProcessKillsOneThatIgnoresTerm(t *testing.T) {
	t.Parallel()

	config := quietConfig(t)
	command := waiting(t, "trap '' TERM", "--user-data-dir="+config.ProfileDir)
	start := time.Now()

	lockTo(t, config.ProfileDir, command.Process.Pid)

	if err := stopProcess(config, command.Process.Pid); err != nil {
		t.Fatal(err)
	}

	if alive(t, command.Process.Pid) {
		t.Error("it still runs")
	}

	if took := time.Since(start); took < 10*time.Second {
		t.Errorf("killed after %s, before the 10s it is given to close", took)
	}
}

// kill ends a process at once.
func TestKill(t *testing.T) {
	t.Parallel()

	command := waiting(t, "trap '' TERM")
	kill(command.Process.Pid)

	if !waitFor(2*time.Second, func() bool { return !alive(t, command.Process.Pid) }) {
		t.Error("it still runs")
	}
}
