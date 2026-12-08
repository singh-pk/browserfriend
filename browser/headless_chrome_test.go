//go:build !windows

package browser_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/internal/proc"
)

// A throwaway headless Chrome leaves no process and no profile behind. Run with BF_CDP_TEST=1. Not
// parallel: it points os.TempDir at a folder of its own.
func TestHeadlessLeavesNothing(t *testing.T) {
	browsertest.Require(t)

	executable := browsertest.Chrome(t)
	temporaryFolder := t.TempDir()
	t.Setenv("TMPDIR", temporaryFolder)

	webSocket, stop, err := browser.Headless(executable)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(stop) // a failed check below must not leave Chrome running

	profiles, _ := filepath.Glob(filepath.Join(temporaryFolder, "browserfriend-headless-*")) // Chrome on Linux adds its own folder

	up := false
	for deadline := time.Now().Add(10 * time.Second); !up && time.Now().Before(deadline); {
		up = answers(webSocketPort(webSocket)) // a Chrome busy under parallel load can miss one probe
	}

	if len(profiles) != 1 || !up {
		t.Fatalf("headless Chrome not running in its own profile: %v", profiles)
	}

	profile := profiles[0]

	stop()

	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Errorf("left behind: %s", profile)
	}

	if pids := proc.On(profile); len(pids) > 0 {
		t.Errorf("processes left running: %v", pids)
	}
}
