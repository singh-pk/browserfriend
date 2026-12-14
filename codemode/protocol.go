package codemode

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
)

// The server and the worker running a program talk in lines of JSON, one message per line. The server
// sends start first; the worker asks with call and help, each with an id, and the server answers
// each with reply and the same id (calls from batch are in flight together); the worker ends with
// done.
const (
	operationStart = "start" // server: run Code under Limits; Global.Names are the functions it can call; Version is the server's
	operationCall  = "call"  // worker: run Name on Args
	operationHelp  = "help"  // worker: the help of Name
	operationReply = "reply" // server: the answer to the message with ID
	operationDone  = "done"  // worker: the program's result (its JSON as Text), or its error
)

type message struct {
	Operation string            `json:"op"`
	ID        int64             `json:"id,omitempty"`
	Version   string            `json:"version,omitempty"` // start: the server's version, which the worker must be
	Code      string            `json:"code,omitempty"`
	Limits    *Limits           `json:"limits,omitempty"`
	Global    string            `json:"global,omitempty"`
	Names     []string          `json:"names,omitempty"`
	Programs  map[string]string `json:"programs,omitempty"` // start: the saved programs (Env.Programs)
	Name      string            `json:"name,omitempty"`
	Args      json.RawMessage   `json:"args,omitempty"`
	Text      string            `json:"text,omitempty"`
	Failed    bool              `json:"failed,omitempty"` // Text is an error message
}

// maxLine is the longest message the server reads from a worker: a call's arguments (maxArgs, counted
// as written) or a result, with room to spare: six times the cap, as if every character were escaped
// as \u003c. A longer one is a worker gone wrong.
const maxLine = 6*maxArgs + 64<<10

// errGarbled is a worker that wrote something other than the protocol.
var errGarbled = errors.New("it wrote output that is not the protocol")

// lines reads messages, each at most max bytes (0: any size).
type lines struct {
	scanner *bufio.Scanner
	max     int
}

func newLines(reader io.Reader, max int) *lines {
	if max == 0 {
		max = math.MaxInt
	}

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64<<10), max)

	return &lines{scanner: scanner, max: max}
}

func (l *lines) next() (message, error) {
	if !l.scanner.Scan() {
		err := l.scanner.Err()
		switch {
		case errors.Is(err, bufio.ErrTooLong):
			return message{}, fmt.Errorf("%w: a line over %d MB", errGarbled, l.max>>20)
		case err == nil:
			err = io.EOF
		}

		return message{}, err
	}

	var received message
	if err := json.Unmarshal(l.scanner.Bytes(), &received); err != nil {
		return message{}, fmt.Errorf("%w: %v", errGarbled, err)
	}

	return received, nil
}

// sender writes messages, one at a time.
type sender struct {
	mutex  sync.Mutex
	writer io.Writer
}

// send writes outgoing as one line.
func (s *sender) send(outgoing message) error {
	encoded, err := json.Marshal(outgoing)
	if err != nil {
		return err
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	_, err = s.writer.Write(append(encoded, '\n'))

	return err
}
