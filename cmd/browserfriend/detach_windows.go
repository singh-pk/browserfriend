//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// detachedProcess is Windows' DETACHED_PROCESS, which package syscall does not name.
const detachedProcess = 0x00000008

// detach starts the background session without the console of the run that started it, so it
// outlives it.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
}
