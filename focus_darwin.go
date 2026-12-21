package browserfriend

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	lsappinfoPID = regexp.MustCompile(`\bpid\s*=\s*(\d+)`)
	hidIdleTime  = regexp.MustCompile(`"HIDIdleTime"\s*=\s*(\d+)`)
)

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

// sinceInput is how long ago the person last used the mouse, trackpad or keyboard, from the HID system's
// idle time in ioreg (part of macOS): it needs no permission. Input a program sends to a page through
// DevTools does not count. When it cannot tell, it says the input was long ago.
var sinceInput = func() time.Duration {
	output, err := exec.Command("/usr/sbin/ioreg", "-c", "IOHIDSystem", "-r", "-d", "1", "-k", "HIDIdleTime").Output()
	if err != nil {
		return longAgo
	}

	match := hidIdleTime.FindSubmatch(output)
	if match == nil {
		return longAgo
	}

	nanoseconds, err := strconv.ParseInt(string(match[1]), 10, 64)
	if err != nil {
		return longAgo
	}

	return time.Duration(nanoseconds)
}
