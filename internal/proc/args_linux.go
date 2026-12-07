package proc

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// Args returns a live process's arguments, or alive false when there is no such process or only its
// exit status is left (a zombie).
func Args(pid int) (args []string, alive bool, err error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if s := string(stat); strings.Contains(s, ") Z ") || strings.Contains(s, ") X ") {
		return nil, false, nil
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00"), true, nil
}

// candidates are every process: On checks each one's arguments.
func candidates(string) []int {
	entries, _ := os.ReadDir("/proc")
	var pids []int
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}
