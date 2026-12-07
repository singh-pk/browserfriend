//go:build !windows

package browser

import (
	"os/exec"
	"syscall"
)

// detach starts the browser in its own session so it outlives this process.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// killGroup ends the process and every process in its group (detach made it the group's leader).
func killGroup(cmd *exec.Cmd) {
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
