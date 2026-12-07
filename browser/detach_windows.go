//go:build windows

package browser

import (
	"os/exec"
	"syscall"
)

const detachedProcess = 0x00000008
const createNewProcessGroup = 0x00000200

// detach starts the browser detached from the engine's console so it outlives the engine.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | createNewProcessGroup}
}

// killGroup ends the process; Chrome's helpers on Windows end with it.
func killGroup(cmd *exec.Cmd) {
	cmd.Process.Kill()
}
