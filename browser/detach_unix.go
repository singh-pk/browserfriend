//go:build !windows

package browser

import (
	"os/exec"
	"syscall"
)

// detach starts the browser in its own session so it outlives this process.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// killGroup ends the process and every process in its group (detach made it the group's leader).
func killGroup(command *exec.Cmd) {
	syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
}
