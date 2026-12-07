// Package chrometest starts a test's own Chrome so that its cleanup leaves nothing behind: the browser
// runs in a process group of its own, the whole group is killed when the test ends, and the cleanup
// waits until no process still uses the profile folder, so the test's temporary folder can be removed.
// It is imported only by tests, and depends on no engine package (cdp's own tests use it).
package chrometest

import (
	"os/exec"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/chromeproc"
)

// Start starts cmd, a Chrome on the profile folder dir, in a process group of its own and ends it, with
// every helper, when the test ends. Register dir's removal (t.TempDir) before calling Start, so the
// cleanup runs first.
func Start(t testing.TB, cmd *exec.Cmd, dir string) error {
	t.Helper()
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	t.Cleanup(func() {
		killGroup(cmd)
		cmd.Wait()
		Gone(t, dir)
	})
	return nil
}

// Gone waits up to 10 seconds until no process uses the profile folder dir, and logs the ones left.
func Gone(t testing.TB, dir string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		left := chromeproc.On(dir)
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Logf("processes still using %s: %v", dir, left)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}
