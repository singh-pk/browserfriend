package proc

import (
	"encoding/binary"
	"errors"
	"os/exec"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

// procargs2 builds kern.procargs2 for args: the count, the executable path, padding, the arguments
// and the environment.
func procargs2(args ...string) []byte {
	raw := binary.LittleEndian.AppendUint32(nil, uint32(len(args)))

	raw = append(raw, "/bin/exe\x00\x00\x00\x00"...)
	for _, argument := range args {
		raw = append(raw, argument+"\x00"...)
	}

	return append(raw, "HOME=/x\x00"...)
}

// fakeDarwin answers ps with each state in turn (the last one repeats) and kern.procargs2 with raw or
// err.
func fakeDarwin(raw []byte, err error, ps ...string) darwin {
	calls := 0

	return darwin{
		ps: func(int) ([]byte, error) {
			output := ps[min(calls, len(ps)-1)]
			calls++

			if output == "" {
				return nil, &exec.ExitError{} // ps exits 1 when there is no such process
			}

			if output == "error" {
				return nil, errors.New("ps: cannot run")
			}

			return []byte(output), nil
		},
		procargs: func(int) ([]byte, error) { return raw, err },
		uid:      501,
	}
}

// The macOS reader: arguments from the kernel when it gives them; no process, a zombie, or one that
// ended in between is not alive; ps failing is an error, not "no process"; and a live process of
// another user, whose arguments the kernel refuses (EINVAL), is alive with no arguments, so a stale
// lock naming a pid since reused by a system daemon never counts as the browser nor blocks a launch.
func TestDarwinArgs(t *testing.T) {
	t.Parallel()

	good := procargs2("chrome", "--user-data-dir=/p/acct 2")
	for _, test := range []struct {
		name      string
		reader    darwin
		args      []string
		alive     bool
		wantError bool
	}{
		{"own process", fakeDarwin(good, nil, "Ss 501"), []string{"chrome", "--user-data-dir=/p/acct 2"}, true, false},
		{"no such process", fakeDarwin(good, nil, ""), nil, false, false},
		{"zombie", fakeDarwin(good, nil, "Z 501"), nil, false, false},
		{"ps fails", fakeDarwin(good, nil, "error"), nil, false, true},
		{"ended in between", fakeDarwin(nil, unix.EINVAL, "S 501", ""), nil, false, false},
		{"another user's daemon", fakeDarwin(nil, unix.EINVAL, "Ss 0"), nil, true, false},
		{"own process unreadable", fakeDarwin(nil, unix.EINVAL, "S 501"), nil, false, true},
		{"no user from ps", fakeDarwin(nil, unix.EINVAL, "S"), nil, false, true},
		{"garbled user from ps", fakeDarwin(nil, unix.EINVAL, "S x"), nil, false, true},
		{"garbled arguments", fakeDarwin([]byte{1, 0}, nil, "S 501"), nil, false, true},
	} {
		args, alive, err := test.reader.args(42)
		if !slices.Equal(args, test.args) || alive != test.alive || (err != nil) != test.wantError {
			t.Errorf("%s: %q alive %v err %v", test.name, args, alive, err)
		}
	}
}

// The real system: launchd (pid 1, root) is alive with no arguments, not an error.
func TestDarwinArgsOfRoot(t *testing.T) {
	t.Parallel()

	if system.uid == 0 {
		t.Skip("root reads every process")
	}

	if args, alive, err := Args(1); err != nil || !alive || len(args) != 0 {
		t.Errorf("pid 1: %q %v %v", args, alive, err)
	}
}

func TestParseProcessArguments(t *testing.T) {
	t.Parallel()

	if got, err := parseProcessArguments(procargs2("a", "b c", "")); err != nil || !slices.Equal(got, []string{"a", "b c", ""}) {
		t.Errorf("%q %v", got, err)
	}

	for _, raw := range [][]byte{nil, {1, 0, 0}, binary.LittleEndian.AppendUint32(nil, 3), append(binary.LittleEndian.AppendUint32(nil, 2), "/bin/exe\x00\x00a\x00"...)} {
		if _, err := parseProcessArguments(raw); err == nil {
			t.Errorf("%q parsed", raw)
		}
	}
}
