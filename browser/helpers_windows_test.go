package browser

import "testing"

// closedPort is a local port nothing listens on: one the system just handed out and freed.
func closedPort(t *testing.T) int {
	t.Helper()
	return freedPort(t)
}
