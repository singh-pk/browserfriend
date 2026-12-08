//go:build !windows

package browser_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/internal/proc"
)

// A throwaway headless Chrome (printing a PDF, drawing an image) leaves no process and no profile
// behind. Run with BF_CDP_TEST=1.
func TestHeadlessLeavesNothing(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	executable := browsertest.Chrome(t)
	temporaryFolder := t.TempDir()

	webSocket, stop, err := browser.Headless(context.Background(), executable, temporaryFolder, "product-print-")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(stop) // a failed check below must not leave Chrome running

	entries, _ := os.ReadDir(temporaryFolder)

	up := false
	for deadline := time.Now().Add(10 * time.Second); !up && time.Now().Before(deadline); {
		up = answers(webSocketPort(webSocket)) // a Chrome busy under parallel load can miss one probe
	}

	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "product-print-") || !up {
		t.Fatalf("headless Chrome not running in its own profile: %v", entries)
	}

	profile := filepath.Join(temporaryFolder, entries[0].Name())

	stop()

	if entries, _ := os.ReadDir(temporaryFolder); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}

	if pids := proc.On(profile); len(pids) > 0 {
		t.Errorf("processes left running: %v", pids)
	}
}
