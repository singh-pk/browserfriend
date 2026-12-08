package codemode

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

// lines reads one message a line, of any length up to its max, and tells a clean end from a line cut
// short, garbled or too long.
func TestLines(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 200<<10) // past the reader's 64 KB buffer
	reader := newLines(strings.NewReader(`{"op":"call","id":7,"name":"echo","args":{"a":1}}`+"\n"+`{"op":"done","text":"`+long+`"}`+"\n"), 0)

	if received, err := reader.next(); err != nil || received.Operation != operationCall || received.ID != 7 || received.Name != "echo" || string(received.Args) != `{"a":1}` {
		t.Errorf("first: %+v, %v", received, err)
	}

	if received, err := reader.next(); err != nil || received.Operation != operationDone || received.Text != long {
		t.Errorf("long line: %d bytes, %v", len(received.Text), err)
	}

	if _, err := reader.next(); err != io.EOF {
		t.Errorf("at the end: %v, want EOF", err)
	}

	for in, want := range map[string]error{
		`{"op":"done"`:                 errGarbled, // cut short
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

	pipeReader, pipeWriter := io.Pipe()
	out := &sender{writer: pipeWriter}

	const messages = 50

	text := strings.Repeat("y", 100<<10)

	var waitGroup sync.WaitGroup

	for i := range messages {
		waitGroup.Go(func() {
			if err := out.send(message{Operation: operationReply, ID: int64(i + 1), Text: text}); err != nil {
				t.Error(err)
			}
		})
	}

	go func() { waitGroup.Wait(); pipeWriter.Close() }()

	reader := newLines(pipeReader, 0)
	seen := map[int64]bool{}

	for {
		received, err := reader.next()
		if err == io.EOF {
			break
		}

		if err != nil || received.Text != text || seen[received.ID] {
			t.Fatalf("message %d: %v", received.ID, err)
		}

		seen[received.ID] = true
	}

	if len(seen) != messages {
		t.Errorf("%d of %d messages", len(seen), messages)
	}

	if err := out.send(message{Operation: operationCall, Args: json.RawMessage("{")}); err == nil {
		t.Error("sent arguments that are not JSON")
	}

	if err := out.send(message{Operation: operationDone}); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("send on a closed pipe: %v", err)
	}
}
