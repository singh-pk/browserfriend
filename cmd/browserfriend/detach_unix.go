//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// detach starts the background session in its own session, so it outlives the run that started it
// and a terminal's hangup doesn't reach it.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
