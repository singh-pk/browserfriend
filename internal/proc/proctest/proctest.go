// Package proctest starts a test's own Chrome so that its cleanup leaves nothing behind: the browser
// runs in a process group of its own, the whole group is killed when the test ends, and the cleanup
// waits until no process still uses the profile folder, so the test's temporary folder can be removed.
// Script writes a shell script for a test to run in place of a browser. It is imported only by tests
// and depends only on proc.
package proctest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/internal/proc"
)

// Script writes body as a shell script, executable, in a temporary folder of the test's and returns its
// path. The test is skipped on Windows, which runs no shell scripts.
func Script(t testing.TB, body string) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the browser")
	}

	path := filepath.Join(t.TempDir(), "chrome")

	// While the file is open for writing, a process another test forks in that moment holds it open too,
	// and running the file then fails with "text file busy" (golang.org/issue/22315). Forks wait for
	// ForkLock, so none happens while it is held.
	syscall.ForkLock.RLock()

	err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755)

	syscall.ForkLock.RUnlock()

	if err != nil {
		t.Fatal(err)
	}

	return path
}

// Start starts command, a Chrome on the profile folder directory, in a process group of its own and
// ends it, with every helper, when the test ends. Register directory's removal (t.TempDir) before
// calling Start, so the cleanup runs first.
func Start(t testing.TB, command *exec.Cmd, directory string) error {
	t.Helper()
	ownGroup(command)

	if err := command.Start(); err != nil {
		return err
	}

	t.Cleanup(func() {
		killGroup(command)
		command.Wait()
		Gone(t, directory)
	})

	return nil
}

// Gone waits up to 10 seconds until no process uses the profile folder directory, and logs the ones
// left.
func Gone(t testing.TB, directory string) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)

	for {
		left := proc.On(directory)
		if len(left) == 0 {
			return
		}

		if time.Now().After(deadline) {
			t.Logf("processes still using %s: %v", directory, left)
			return
		}

		time.Sleep(50 * time.Millisecond)
	}
}
