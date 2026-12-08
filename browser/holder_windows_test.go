package browser

import (
	"strings"
	"testing"
)

// On Windows a browser that holds the profile cannot be checked, so it is never stopped as a process.
func TestStopProcessOnWindows(t *testing.T) {
	t.Parallel()

	if err := stopProcess(temporaryConfig(t), 42); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Errorf("stopProcess: %v", err)
	}
}
