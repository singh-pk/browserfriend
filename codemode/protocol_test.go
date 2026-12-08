package codemode

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

// lines reads one message a line, of any length up to its max, and tells a clean end from one cut
// short or garbled.
func TestLines(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 200<<10) // past the reader's 64 KB buffer
	rd := newLines(strings.NewReader(`{"op":"call","id":7,"name":"echo","args":{"a":1}}`+"\n"+`{"op":"done","text":"`+long+`"}`+"\n"), 0)
	if m, err := rd.next(); err != nil || m.Operation != opCall || m.ID != 7 || m.Name != "echo" || string(m.Args) != `{"a":1}` {
		t.Errorf("first: %+v, %v", m, err)
	}
	if m, err := rd.next(); err != nil || m.Operation != opDone || m.Text != long {
		t.Errorf("long line: %d bytes, %v", len(m.Text), err)
	}
	if _, err := rd.next(); err != io.EOF {
		t.Errorf("at the end: %v, want EOF", err)
	}

	for in, want := range map[string]error{
		`{"op":"done"`:                 io.ErrUnexpectedEOF,
		"not json\n":                   errGarbled,
		`{"op":"done","text":"` + long: errGarbled, // over max before its end
	} {
		if _, err := newLines(strings.NewReader(in), 100<<10).next(); !errors.Is(err, want) {
			t.Errorf("%.20s: %v, want %v", in, err, want)
		}
	}
}

// sender writes each message whole on its own line, even from many goroutines at once.
func TestSender(t *testing.T) {
	t.Parallel()
	pr, pw := io.Pipe()
	s := &sender{w: pw}
	const n = 50
	text := strings.Repeat("y", 100<<10)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if err := s.send(message{Operation: opReply, ID: int64(i + 1), Text: text}); err != nil {
				t.Error(err)
			}
		})
	}
	go func() { wg.Wait(); pw.Close() }()
	rd := newLines(pr, 0)
	seen := map[int64]bool{}
	for {
		m, err := rd.next()
		if err == io.EOF {
			break
		}
		if err != nil || m.Text != text || seen[m.ID] {
			t.Fatalf("message %d: %v", m.ID, err)
		}
		seen[m.ID] = true
	}
	if len(seen) != n {
		t.Errorf("%d of %d messages", len(seen), n)
	}

	if err := s.send(message{Operation: opCall, Args: json.RawMessage("{")}); err == nil {
		t.Error("sent arguments that are not JSON")
	}
	if err := s.send(message{Operation: opDone}); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("send on a closed pipe: %v", err)
	}
}
