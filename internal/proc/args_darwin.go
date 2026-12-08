package proc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Args returns a live process's arguments, each whole (from the kernel, not ps's space-joined line),
// or alive false when there is no such process or only its exit status is left (a zombie). The
// kernel does not give another user's process arguments: such a process is reported alive with no
// arguments, since it cannot be a browser this user started.
func Args(pid int) (args []string, alive bool, err error) { return system.args(pid) }

// darwin is what Args asks the system; tests replace it.
type darwin struct {
	ps       func(pid int) ([]byte, error) // ps -o stat=,uid= for the process
	procargs func(pid int) ([]byte, error) // kern.procargs2
	uid      int                           // this process's user
}

var system = darwin{
	ps: func(pid int) ([]byte, error) {
		return exec.Command("/bin/ps", "-o", "stat=,uid=", "-p", strconv.Itoa(pid)).Output()
	},
	procargs: func(pid int) ([]byte, error) { return unix.SysctlRaw("kern.procargs2", pid) },
	uid:      os.Getuid(),
}

// candidates are the processes whose command line holds directory anywhere: a quick first pass that On
// then checks argument by argument.
func candidates(directory string) []int {
	output, _ := exec.Command("/usr/bin/pgrep", "-f", regexp.QuoteMeta(directory)).Output()

	var pids []int

	for _, field := range strings.Fields(string(output)) {
		if pid, err := strconv.Atoi(field); err == nil {
			pids = append(pids, pid)
		}
	}

	return pids
}

func (d darwin) args(pid int) ([]string, bool, error) {
	status, err := d.state(pid)
	if err != nil || !status.alive {
		return nil, false, err
	}

	raw, err := d.procargs(pid)
	if err != nil {
		if again, againErr := d.state(pid); againErr == nil && !again.alive {
			return nil, false, nil // it ended in between
		}

		if status.uid != d.uid {
			return nil, true, nil // another user's process (a system daemon): never this user's browser
		}

		return nil, false, err
	}

	args, err := parseProcessArguments(raw)

	return args, err == nil, err
}

// processState is what ps says of a process.
type processState struct {
	alive bool // running, not a zombie
	uid   int  // its user
}

// state asks ps whether pid is running and not a zombie, and whose it is.
func (d darwin) state(pid int) (processState, error) {
	output, err := d.ps(pid)

	fields := strings.Fields(string(output))
	if len(fields) == 0 {
		var exitError *exec.ExitError
		if err == nil || errors.As(err, &exitError) {
			return processState{}, nil // ps found no such process
		}

		return processState{}, err
	}

	alive := !strings.HasPrefix(fields[0], "Z")
	if !alive {
		return processState{}, nil
	}

	// Without its user the process cannot be told apart from ours: an error, never "another user's".
	if len(fields) < 2 {
		return processState{}, fmt.Errorf("ps gave no user for pid %d: %q", pid, output)
	}

	uid, err := strconv.Atoi(fields[1])
	if err != nil {
		return processState{}, fmt.Errorf("ps gave no user for pid %d: %q", pid, output)
	}

	return processState{alive: true, uid: uid}, nil
}

// parseProcessArguments reads kern.procargs2: the argument count, the executable path, padding, then
// the arguments, each ended by a NUL (the environment follows).
func parseProcessArguments(raw []byte) ([]string, error) {
	if len(raw) < 4 {
		return nil, errors.New("short process arguments")
	}

	count := int(binary.LittleEndian.Uint32(raw[:4]))
	rest := raw[4:]

	pathEnd := bytes.IndexByte(rest, 0)
	if pathEnd < 0 {
		return nil, errors.New("unreadable process arguments")
	}

	rest = rest[pathEnd:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}

	args := make([]string, 0, count)
	for range count {
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			return nil, errors.New("unreadable process arguments")
		}

		args = append(args, string(rest[:end]))
		rest = rest[end+1:]
	}

	return args, nil
}
