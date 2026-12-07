// Package chromeproc finds the processes of a Chrome running on a profile folder: the browser and every
// helper it started (renderers, GPU, network), which all carry the profile folder on their command line.
// A profile folder is free to remove only once all of them have ended.
package chromeproc

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// ErrNoLookup: this system gives no process's arguments (Windows, where Chrome's lockfile tells instead).
var ErrNoLookup = errors.New("no process lookup on this system")

// On lists the live processes with an argument that names the profile folder dir (zombies excluded),
// or nil on Windows, where Chrome's lockfile tells instead. A folder whose path only begins the same
// ("chrome-profile 2", "chrome-profile-2") is another profile.
func On(dir string) []int {
	if runtime.GOOS == "windows" || dir == "" {
		return nil
	}
	var pids []int
	for _, pid := range candidates(dir) {
		if pid == os.Getpid() {
			continue
		}
		args, alive, err := Args(pid)
		if err != nil || !alive {
			continue
		}
		for _, a := range args {
			if names(a, dir) {
				pids = append(pids, pid)
				break
			}
		}
	}
	return pids
}

// candidates are the processes whose command line holds dir anywhere: a quick first pass that On then
// checks argument by argument.
func candidates(dir string) []int {
	if runtime.GOOS == "linux" {
		entries, _ := os.ReadDir("/proc")
		var pids []int
		for _, e := range entries {
			if pid, err := strconv.Atoi(e.Name()); err == nil {
				pids = append(pids, pid)
			}
		}
		return pids
	}
	out, _ := exec.Command("/usr/bin/pgrep", "-f", regexp.QuoteMeta(dir)).Output()
	var pids []int
	for _, f := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(f); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// names reports whether a command-line argument names dir itself, or a path inside it: the whole
// argument, or the whole value of a --flag=value argument, is dir or starts with dir and a slash. A
// longer path that starts with dir ("acct 2") or ends with it ("/other/p/acct") is another folder.
func names(arg, dir string) bool {
	if strings.HasPrefix(arg, "--") {
		if _, v, ok := strings.Cut(arg, "="); ok {
			arg = v
		}
	}
	return arg == dir || strings.HasPrefix(arg, strings.TrimSuffix(dir, "/")+"/")
}

// HasArg reports whether args holds flag as a whole argument ("--user-data-dir=/p" is not
// "--user-data-dir=/p 2").
func HasArg(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}
