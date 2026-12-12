package browserfriend

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var lsappinfoPID = regexp.MustCompile(`\bpid\s*=\s*(\d+)`)

// frontApp is the process id of the app in front, from lsappinfo (part of macOS); 0 when it cannot
// tell. It is a variable so tests can stand in for the system.
var frontApp = func() int {
	front, err := exec.Command("/usr/bin/lsappinfo", "front").Output()
	if err != nil {
		return 0
	}

	info, err := exec.Command("/usr/bin/lsappinfo", "info", "-only", "pid", strings.TrimSpace(string(front))).Output()
	if err != nil {
		return 0
	}

	match := lsappinfoPID.FindSubmatch(info)
	if match == nil {
		return 0
	}

	pid, _ := strconv.Atoi(string(match[1]))

	return pid
}

// bringForward makes the app with pid the front app again, through AppKit's NSRunningApplication (in a
// JavaScript for Automation script): it sends no Apple Event, so it needs no permission to control the
// app.
var bringForward = func(pid int) {
	script := "ObjC.import('AppKit'); $.NSRunningApplication.runningApplicationWithProcessIdentifier(" + strconv.Itoa(pid) + ").activateWithOptions(0)"
	exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", script).Run()
}
