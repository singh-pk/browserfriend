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

// candidates are the processes whose command line holds dir anywhere: a quick first pass that On then
// checks argument by argument.
func candidates(dir string) []int {
	out, _ := exec.Command("/usr/bin/pgrep", "-f", regexp.QuoteMeta(dir)).Output()
	var pids []int
	for _, f := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(f); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

func (d darwin) args(pid int) ([]string, bool, error) {
	st, err := d.state(pid)
	if err != nil || !st.alive {
		return nil, false, err
	}
	raw, err := d.procargs(pid)
	if err != nil {
		if again, lerr := d.state(pid); lerr == nil && !again.alive {
			return nil, false, nil // it ended in between
		}
		if st.uid != d.uid {
			return nil, true, nil // another user's process (a system daemon): never this user's browser
		}
		return nil, false, err
	}
	args, err := parseProcArgs(raw)
	return args, err == nil, err
}

// procState is what ps says of a process.
type procState struct {
	alive bool // running, not a zombie
	uid   int  // its user
}

// state asks ps whether pid is running and not a zombie, and whose it is.
func (d darwin) state(pid int) (procState, error) {
	out, err := d.ps(pid)
	f := strings.Fields(string(out))
	if len(f) == 0 {
		var exit *exec.ExitError
		if err == nil || errors.As(err, &exit) {
			return procState{}, nil // ps found no such process
		}
		return procState{}, err
	}
	alive := !strings.HasPrefix(f[0], "Z")
	if !alive {
		return procState{}, nil
	}
	// Without its user the process cannot be told apart from ours: an error, never "another user's".
	if len(f) < 2 {
		return procState{}, fmt.Errorf("ps gave no user for pid %d: %q", pid, out)
	}
	uid, err := strconv.Atoi(f[1])
	if err != nil {
		return procState{}, fmt.Errorf("ps gave no user for pid %d: %q", pid, out)
	}
	return procState{alive: true, uid: uid}, nil
}

// parseProcArgs reads kern.procargs2: the argument count, the executable path, padding, then the
// arguments, each ended by a NUL (the environment follows).
func parseProcArgs(raw []byte) ([]string, error) {
	if len(raw) < 4 {
		return nil, errors.New("short process arguments")
	}
	argc := int(binary.LittleEndian.Uint32(raw[:4]))
	rest := raw[4:]
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil, errors.New("unreadable process arguments")
	}
	rest = rest[i:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	args := make([]string, 0, argc)
	for range argc {
		j := bytes.IndexByte(rest, 0)
		if j < 0 {
			return nil, errors.New("unreadable process arguments")
		}
		args = append(args, string(rest[:j]))
		rest = rest[j+1:]
	}
	return args, nil
}
