package codemode

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// The server and the worker running a program talk in lines of JSON, one message per line. The server
// sends start first; the worker asks with call, help and lookup, each with an id, and the server answers
// each with reply and the same id (calls from batch are in flight together); the worker ends with
// done.
const (
	opStart  = "start"  // server: run Code under Limits; Global.Names are the functions it can call; Version is the server's
	opCall   = "call"   // worker: run Name on Args
	opHelp   = "help"   // worker: the help of Name
	opLookup = "lookup" // worker: why Name is not a function a program can call
	opReply  = "reply"  // server: the answer to the message with ID
	opDone   = "done"   // worker: the program's result (its JSON as Text), or its error
)

type message struct {
	Operation string          `json:"op"`
	ID        int64           `json:"id,omitempty"`
	Version   string          `json:"version,omitempty"` // start: the server's version, which the worker must be
	Code      string          `json:"code,omitempty"`
	Limits    *Limits         `json:"limits,omitempty"`
	Global    string          `json:"global,omitempty"`
	Names     []string        `json:"names,omitempty"`
	Name      string          `json:"name,omitempty"`
	Args      json.RawMessage `json:"args,omitempty"`
	Text      string          `json:"text,omitempty"`
	Failed    bool            `json:"failed,omitempty"` // Text is an error message
}

// maxLine is the longest message the server reads from a worker: a call's arguments (maxArgs, counted
// as written) or a result, with room to spare: six times the cap, as if every character were escaped
// as \u003c. A longer one is a worker gone wrong.
const maxLine = 6*maxArgs + 64<<10

// errGarbled is a worker that wrote something other than the protocol.
var errGarbled = errors.New("it wrote output that is not the protocol")

// lines reads messages, each at most max bytes (0: any size).
type lines struct {
	r   *bufio.Reader
	max int
}

func newLines(r io.Reader, max int) *lines {
	return &lines{r: bufio.NewReaderSize(r, 64<<10), max: max}
}

func (l *lines) next() (message, error) {
	var buf []byte
	for {
		chunk, err := l.r.ReadSlice('\n')
		buf = append(buf, chunk...)
		if l.max > 0 && len(buf) > l.max {
			return message{}, fmt.Errorf("%w: a line over %d MB", errGarbled, l.max>>20)
		}
		if err == nil {
			break
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			if err == io.EOF && len(buf) > 0 {
				err = io.ErrUnexpectedEOF
			}
			return message{}, err
		}
	}
	var m message
	if err := json.Unmarshal(buf, &m); err != nil {
		return message{}, fmt.Errorf("%w: %v", errGarbled, err)
	}
	return m, nil
}

// sender writes messages, one at a time.
type sender struct {
	mu sync.Mutex
	w  io.Writer
}

// send writes m as one line.
func (s *sender) send(m message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.w.Write(append(b, '\n'))
	return err
}
