package browser

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Every combination of what is on the port and the profile gets one answer, and only a browser on the
// session's profile is ever closed.
func TestDecidePort(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		s    PortState
		want PortAction
	}{
		{"nothing there", PortState{}, Launch},
		{"our browser answers", PortState{Busy: true, Answers: true, Owned: true, OursAlive: true}, Reuse},
		{"our browser answers, recorded only", PortState{Busy: true, Answers: true, Owned: true}, Reuse},
		{"our browser hung on the port", PortState{Busy: true, OursAlive: true}, CloseStale},
		{"our browser alive without its port", PortState{OursAlive: true}, CloseStale},
		{"another Chrome on the port, ours running elsewhere", PortState{Busy: true, Answers: true, OursAlive: true}, CloseStale},
		{"the person's Chrome on the port", PortState{Busy: true, Answers: true}, MovePort},
		{"another program on the port", PortState{Busy: true}, MovePort},
		{"profile held by something unknown", PortState{Locked: true}, Refuse},
		{"profile held by something unknown, port taken", PortState{Busy: true, Answers: true, Locked: true}, Refuse},
	} {
		if got := DecidePort(c.s); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The probes report what is there: a plain listener is busy but no browser; the session's browser
// answers and is owned; a browser process on the profile is found when nothing answers; a browser
// that answers with no debugging address is busy, nothing more.
func TestProbePort(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	c.Port = silentListener(t)
	if s := probePort(c); !s.Busy || s.Answers || s.OursAlive || DecidePort(s) != MovePort {
		t.Errorf("plain listener: %+v", s)
	}
	held := fakeHolder(t, c.ProfileDir)
	if s := probePort(c); !s.Busy || !s.OursAlive || s.holderPID != held.Process.Pid || DecidePort(s) != CloseStale {
		t.Errorf("hung browser on the profile: %+v", s)
	}

	f := newFakeBrowser(t)
	recordSession(c, f.ws)
	if s := probePort(f.config(c)); !s.Answers || !s.Owned || s.ws != f.ws || DecidePort(s) != Reuse {
		t.Errorf("own browser: %+v", s)
	}
	f.set(func() { f.ws = "" })
	if s := probePort(f.config(c)); !s.Busy || s.Answers || s.Owned {
		t.Errorf("browser with no debugging address: %+v", s)
	}

	c.Port = closedPort(t)
	os.Remove(filepath.Join(c.ProfileDir, "SingletonLock"))
	if s := probePort(c); s.Busy || DecidePort(s) != Launch {
		t.Errorf("free port: %+v", s)
	}
}

// A move to a free port is kept with SavePort before the Config takes it; when it cannot be kept, the
// Config keeps its port.
func TestMoveToFreePort(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	saved := 0
	c.SavePort = func(p int) error { saved = p; return nil }
	if err := moveToFreePort(&c); err != nil || c.Port == 9333 || c.Port != saved {
		t.Errorf("moved to %d, saved %d: %v", c.Port, saved, err)
	}

	c.Port = 9333
	readOnly := errors.New("settings are read-only")
	c.SavePort = func(int) error { return readOnly }
	if err := moveToFreePort(&c); err != readOnly || c.Port != 9333 {
		t.Errorf("unsaved move: port %d, %v", c.Port, err)
	}
}
