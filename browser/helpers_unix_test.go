//go:build !windows

package browser

import (
	"syscall"
	"testing"
)

// closedPort is a local port nothing listens on, for as long as the test runs: a socket is bound to it
// and never listens, so a connection is refused and nothing else can take the port.
func closedPort(t *testing.T) int {
	t.Helper()

	socket, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { syscall.Close(socket) })

	if err := syscall.Bind(socket, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatal(err)
	}

	address, err := syscall.Getsockname(socket)
	if err != nil {
		t.Fatal(err)
	}

	return address.(*syscall.SockaddrInet4).Port
}
