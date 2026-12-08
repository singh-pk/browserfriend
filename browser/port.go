package browser

import (
	"net"
	"strconv"
	"time"
)

// PortState is what the probes found on the session's debugging port and profile.
type PortState struct {
	Busy      bool // something accepts connections on the port
	Answers   bool // a browser's debugging endpoint answered there
	Owned     bool // and it is the session's browser (see ownedWebSocket)
	OursAlive bool // a browser started on the session's profile is running
	Locked    bool // the profile is held by something that cannot be checked

	webSocket string // the debugging websocket that answered
	holderPID int    // the process behind OursAlive
}

// PortAction is what start does about the port.
type PortAction int

const (
	Launch     PortAction = iota // nothing is there: launch the browser on the port
	Reuse                        // the session's browser answers: use it
	CloseStale                   // the session's browser runs but does not answer here: close it, then decide again
	MovePort                     // another program or the person's own browser has the port: launch on a free port, saved with SavePort
	Refuse                       // the profile is held by something that cannot be checked: ask the person
)

// DecidePort decides what to do about the debugging port. It never closes anything but a browser running
// on the session's profile: another program on the port, the person's everyday Chrome or another
// session's browser included, is left alone and the session moves to another port.
func DecidePort(state PortState) PortAction {
	switch {
	case state.Answers && state.Owned:
		return Reuse
	case state.OursAlive:
		// Hung (not answering), or running on another port. A second launch on the same profile would
		// only hand over to it, so it has to go first.
		return CloseStale
	case state.Locked:
		return Refuse
	case state.Busy:
		return MovePort
	}

	return Launch
}

// probePort looks at the session's port and profile. Only what the decision still needs is probed: the
// session's browser answering settles it.
func probePort(config Config) PortState {
	var state PortState

	profile := config.ProfileDir
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(config.Port))

	if connection, err := net.DialTimeout("tcp", address, time.Second); err == nil {
		connection.Close()

		state.Busy = true
		if running := IsRunning(config); running.Running && running.webSocket != "" {
			state.Answers, state.webSocket = true, running.webSocket
			if state.Owned = ownedWebSocket(config, running.webSocket); state.Owned {
				return state
			}
		}
	}

	pid, held := holder(profile)
	state.OursAlive, state.Locked, state.holderPID = held == ourHolder, held == unknownHolder, pid

	return state
}

// moveToFreePort points config at a free port and keeps it with SavePort.
func moveToFreePort(config *Config) error {
	port, err := freePort()
	if err == nil {
		err = config.SavePort(port)
	}

	if err == nil {
		config.Port = port
	}

	return err
}

// freePort asks the system for a local port nothing listens on.
func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()

	return listener.Addr().(*net.TCPAddr).Port, nil
}
