//go:build !windows

package chrometest

import (
	"os/exec"
	"syscall"
)

// ownGroup makes cmd the leader of a process group of its own, which its helpers join.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killGroup kills cmd's process group: the browser and its helpers.
func killGroup(cmd *exec.Cmd) { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
