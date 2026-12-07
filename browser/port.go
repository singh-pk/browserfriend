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
	Owned     bool // and it is the session's browser (see Owned)
	OursAlive bool // a browser started on the session's profile is running
	Locked    bool // the profile is held by something that cannot be checked

	ws        string // the debugging websocket that answered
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
// session's browser included, is left alone and the engine moves to another port.
func DecidePort(s PortState) PortAction {
	switch {
	case s.Answers && s.Owned:
		return Reuse
	case s.OursAlive:
		// Hung (not answering), or running on another port. A second launch on the same profile would
		// only hand over to it, so it has to go first.
		return CloseStale
	case s.Locked:
		return Refuse
	case s.Busy:
		return MovePort
	}
	return Launch
}

// probePort looks at the session's port and profile. Only what the decision still needs is probed: the
// session's browser answering settles it.
func probePort(c Config) PortState {
	var s PortState
	dir := c.ProfileDir
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port))
	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		conn.Close()
		s.Busy = true
		if r := IsRunning(c); r.Running && r.ws != "" {
			s.Answers, s.ws = true, r.ws
			if s.Owned = ownedWS(c, r.ws); s.Owned {
				return s
			}
		}
	}
	pid, st := holder(dir)
	s.OursAlive, s.Locked, s.holderPID = st == ourHolder, st == unknownHolder, pid
	return s
}

// moveToFreePort points c at a free port and keeps it with the product's SavePort.
func moveToFreePort(c *Config) error {
	port, err := freePort()
	if err == nil {
		err = c.SavePort(port)
	}
	if err == nil {
		c.Port = port
	}
	return err
}

// freePort asks the system for a local port nothing listens on.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
