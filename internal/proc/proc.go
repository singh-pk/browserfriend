// Package proc finds the processes of a Chrome running on a profile folder: the browser and every
// helper it started (renderers, GPU, network), which all carry the profile folder on their command line.
// A profile folder is free to remove only once all of them have ended.
package proc

import (
	"errors"
	"os"
	"strings"
)

// ErrNoLookup: this system gives no process's arguments (neither macOS, Linux nor Windows).
var ErrNoLookup = errors.New("no process lookup on this system")

// On lists the live processes with an argument that names the profile folder directory (zombies
// excluded), or nil on a system with no process lookup. A folder whose path only begins the same
// ("chrome-profile 2", "chrome-profile-2") is another profile.
func On(directory string) []int {
	if directory == "" {
		return nil
	}

	var pids []int

	for _, pid := range candidates(directory) {
		if pid == os.Getpid() {
			continue
		}

		args, alive, err := Args(pid)
		if err != nil || !alive {
			continue
		}

		for _, argument := range args {
			if names(argument, directory) {
				pids = append(pids, pid)
				break
			}
		}
	}

	return pids
}

// names reports whether a command-line argument names directory itself, or a path inside it: the whole
// argument, or the whole value of a --flag=value argument, is directory or starts with directory and a
// path separator (on Windows a backslash or a slash). A longer path that starts with directory ("acct
// 2") or ends with it ("/other/p/acct") is another folder.
func names(argument, directory string) bool {
	if strings.HasPrefix(argument, "--") {
		if _, value, ok := strings.Cut(argument, "="); ok {
			argument = value
		}
	}

	inside, ok := strings.CutPrefix(argument, strings.TrimSuffix(directory, string(os.PathSeparator)))

	return ok && (inside == "" || os.IsPathSeparator(inside[0]))
}

// HasArg reports whether args holds flag as a whole argument ("--user-data-dir=/p" is not
// "--user-data-dir=/p 2").
func HasArg(args []string, flag string) bool {
	for _, argument := range args {
		if argument == flag {
			return true
		}
	}

	return false
}
