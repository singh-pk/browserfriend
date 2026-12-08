//go:build windows

package browser

import (
	"os/exec"
	"syscall"
)

const (
	detachedProcess       = 0x00000008
	createNewProcessGroup = 0x00000200
)

// detach starts the browser detached from this process's console so it outlives it.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | createNewProcessGroup}
}

// killGroup ends the process; Chrome's helpers on Windows end with it.
func killGroup(command *exec.Cmd) {
	command.Process.Kill()
}
