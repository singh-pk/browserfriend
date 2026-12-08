//go:build !windows

package proctest

import (
	"os/exec"
	"syscall"
)

// ownGroup makes command the leader of a process group of its own, which its helpers join.
func ownGroup(command *exec.Cmd) { command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killGroup kills command's process group: the browser and its helpers.
func killGroup(command *exec.Cmd) { syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
