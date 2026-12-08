//go:build windows

package browser

import (
	"os/exec"
	"syscall"
)

// detachedProcess is Windows' DETACHED_PROCESS, which package syscall does not name.
const detachedProcess = 0x00000008

// detach starts the browser detached from this process's console so it outlives it.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
}

// killGroup ends the process; Chrome's helpers on Windows end with it.
func killGroup(command *exec.Cmd) {
	command.Process.Kill()
}
