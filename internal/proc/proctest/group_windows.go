//go:build windows

package proctest

import "os/exec"

func ownGroup(*exec.Cmd) {}

// killGroup kills the browser; Chrome's helpers on Windows end with it.
func killGroup(command *exec.Cmd) { command.Process.Kill() }
