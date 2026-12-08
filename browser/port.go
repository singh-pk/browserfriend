package browser

import (
	"net"
	"strconv"
	"time"
)

// portState is what the probes found on the session's debugging port and profile.
type portState struct {
	Busy      bool // something accepts connections on the port
	Owned     bool // the session's browser answers there (see ownedWebSocket)
	OursAlive bool // a browser started on the session's profile is running
	Locked    bool // the profile is held by something that cannot be checked

	webSocket string // the debugging websocket that answered
	holderPID int    // the process behind OursAlive
}

// portAction is what Ensure does about the port.
type portAction int

const (
	launchOnPort portAction = iota // nothing is there: launch the browser on the port
	reuse                          // the session's browser answers: use it
	closeStale                     // the session's browser runs but does not answer here: close it, then decide again
	movePort                       // another program or the person's own browser has the port: launch on a free port, saved with SavePort
	refuse                         // the profile is held by something that cannot be checked: ask the person
)

// decidePort decides what to do about the debugging port. It never closes anything but a browser running
// on the session's profile: another program on the port, the person's everyday Chrome or another
// session's browser included, is left alone and the session moves to another port.
func decidePort(state portState) portAction {
	switch {
	case state.Owned:
		return reuse
	case state.OursAlive:
		// Hung (not answering), or running on another port. A second launch on the same profile would
		// only hand over to it, so it has to go first.
		return closeStale
	case state.Locked:
		return refuse
	case state.Busy:
		return movePort
	}

	return launchOnPort
}

// probePort looks at the session's port and profile. Only what the decision still needs is probed: the
// session's browser answering settles it.
func probePort(config Config) portState {
	var state portState

	profile := config.ProfileDir
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(config.Port))

	if connection, err := net.DialTimeout("tcp", address, time.Second); err == nil {
		connection.Close()

		state.Busy = true
		if webSocket := WebSocketURL(config); webSocket != "" {
			state.webSocket = webSocket
			if state.Owned = ownedWebSocket(config, webSocket); state.Owned {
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
