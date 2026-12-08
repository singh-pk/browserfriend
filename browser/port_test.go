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

	for _, test := range []struct {
		name  string
		state portState
		want  portAction
	}{
		{"nothing there", portState{}, launchOnPort},
		{"our browser answers", portState{Busy: true, Owned: true, OursAlive: true}, reuse},
		{"our browser answers, recorded only", portState{Busy: true, Owned: true}, reuse},
		{"our browser hung on the port", portState{Busy: true, OursAlive: true}, closeStale},
		{"our browser alive without its port", portState{OursAlive: true}, closeStale},
		{"another program or browser on the port", portState{Busy: true}, movePort},
		{"profile held by something unknown", portState{Locked: true}, refuse},
		{"profile held by something unknown, port taken", portState{Busy: true, Locked: true}, refuse},
	} {
		if got := decidePort(test.state); got != test.want {
			t.Errorf("%s: %v, want %v", test.name, got, test.want)
		}
	}
}

// The probes report what is there: a plain listener is busy but no browser; the session's browser
// answers and is owned; a browser process on the profile is found when nothing answers; a browser
// that answers with no debugging address is busy, nothing more.
func TestProbePort(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)

	config.Port = silentListener(t)
	if state := probePort(config); !state.Busy || state.webSocket != "" || state.OursAlive || decidePort(state) != movePort {
		t.Errorf("plain listener: %+v", state)
	}

	held := fakeHolder(t, config.ProfileDir)
	if state := probePort(config); !state.Busy || !state.OursAlive || state.holderPID != held.Process.Pid || decidePort(state) != closeStale {
		t.Errorf("hung browser on the profile: %+v", state)
	}

	fake := newFakeBrowser(t)
	recordSession(config, record{webSocket: fake.webSocket})

	if state := probePort(fake.config(config)); !state.Owned || state.webSocket != fake.webSocket || decidePort(state) != reuse {
		t.Errorf("own browser: %+v", state)
	}

	fake.set(func() { fake.webSocket = "" })

	if state := probePort(fake.config(config)); !state.Busy || state.webSocket != "" || state.Owned {
		t.Errorf("browser with no debugging address: %+v", state)
	}

	config.Port = closedPort(t)
	os.Remove(filepath.Join(config.ProfileDir, "SingletonLock"))

	if state := probePort(config); state.Busy || decidePort(state) != launchOnPort {
		t.Errorf("free port: %+v", state)
	}
}

// A move to a free port is kept with SavePort before the Config takes it; when it cannot be kept, the
// Config keeps its port.
func TestMoveToFreePort(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)
	saved := 0

	config.SavePort = func(port int) error { saved = port; return nil }
	if err := moveToFreePort(&config); err != nil || config.Port == 9333 || config.Port != saved {
		t.Errorf("moved to %d, saved %d: %v", config.Port, saved, err)
	}

	config.Port = 9333
	readOnly := errors.New("settings are read-only")

	config.SavePort = func(int) error { return readOnly }
	if err := moveToFreePort(&config); err != readOnly || config.Port != 9333 {
		t.Errorf("unsaved move: port %d, %v", config.Port, err)
	}
}
