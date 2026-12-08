package proc

import (
	"os"
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

// Windows passes a process one command line, quoted from its arguments; Args splits it back into the
// same arguments, whatever they hold, and On's first pass lists the process.
func TestArgsWindows(t *testing.T) {
	t.Parallel()

	want := []string{`--user-data-dir=C:\p\acct 2`, `say "hi"`, `ends in \`, `a\\"b`, "", "ünïcödé ✓"}
	pid := stand(t, want...)

	args, alive, err := Args(pid)
	if err != nil || !alive || len(args) == 0 || !slices.Equal(args[1:], want) {
		t.Errorf("Args = %q %v %v, want %q after the program", args, alive, err, want)
	}

	if !slices.Contains(candidates(""), pid) {
		t.Errorf("candidates do not list %d", pid)
	}
}

// A process that has ended is not alive, though a handle still open to it keeps it in the process
// table.
func TestArgsWindowsEnded(t *testing.T) {
	t.Parallel()
	pid := stand(t, "--user-data-dir=ended")

	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)

	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}

	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}

	if event, err := windows.WaitForSingleObject(handle, 10_000); err != nil || event != windows.WAIT_OBJECT_0 {
		t.Fatalf("the process did not end: %v %v", event, err)
	}

	if args, alive, err := Args(pid); alive || err != nil {
		t.Errorf("an ended process: %q %v %v", args, alive, err)
	}
}
