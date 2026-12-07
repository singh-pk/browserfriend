//go:build windows

package chrometest

import "os/exec"

func ownGroup(*exec.Cmd) {}

// killGroup kills the browser; Chrome's helpers on Windows end with it.
func killGroup(cmd *exec.Cmd) { cmd.Process.Kill() }
