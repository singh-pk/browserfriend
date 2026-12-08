package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"
)

// WorkerCommand is the server's hidden command that runs one program: Serve on its standard input and
// output.
const WorkerCommand = "codemode-worker"

// Serve is the worker: it caps this process's memory and stack (guard), reads the program from in, runs
// it with every call asked of the server over in and out, writes the result, and returns the exit
// code. It is the whole of the process: nothing else may write to out. version is this binary's
// server version: a program from a server of another version is refused.
//
// A program can be stuck where nothing interrupts it (a regular expression that backtracks without
// end), so the worker never outlives its server: exit (os.Exit) ends the process grace after the
// server closes the pipe, and grace past the program's time limit in any case.
func Serve(in io.Reader, out io.Writer, version string, exit func(code int)) int {
	guard(os.Stderr)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	server := &proxy{out: &sender{writer: out}, waiting: map[int64]chan message{}}
	reader := newLines(in, 0)

	start, err := reader.next()
	if err != nil || start.Operation != operationStart || start.Limits == nil {
		fmt.Fprintln(os.Stderr, "codemode-worker: no program to run:", err)
		return 2
	}

	if start.Version != version {
		refusal := fmt.Sprintf("the server was updated: restart the session (this session runs %s, the installed server is %s)", start.Version, version)
		server.out.send(message{Operation: operationDone, Text: refusal, Failed: true})

		return 1
	}

	timers := &exitTimers{exit: exit}
	defer timers.stop()

	timers.after(start.Limits.Time+grace, "the program outlived its time limit")

	go server.read(reader, func() {
		cancel()
		timers.after(grace, "the server closed the pipe")
	})

	result, err := Run(ctx, server.env(ctx, start.Global, start.Names), *start.Limits, start.Code)

	done := message{Operation: operationDone, Text: string(result)} // a string, so the server gets the JSON byte for byte
	if err != nil {
		done = message{Operation: operationDone, Text: err.Error(), Failed: true}
	}

	if server.out.send(done) != nil {
		return 1
	}

	return 0
}

// exitTimers end the worker's process from a timer, until stop (Serve returned, and the process exits
// anyway).
type exitTimers struct {
	exit    func(code int)
	mutex   sync.Mutex
	timers  []*time.Timer
	stopped bool
}

// after exits with 1 in delay, saying why on stderr.
func (t *exitTimers) after(delay time.Duration, why string) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	if t.stopped {
		return
	}

	t.timers = append(t.timers, time.AfterFunc(delay, func() {
		t.mutex.Lock()
		stopped := t.stopped
		t.mutex.Unlock()

		if !stopped {
			fmt.Fprintf(os.Stderr, "codemode-worker: %s; exiting\n", why)
			t.exit(1)
		}
	}))
}

func (t *exitTimers) stop() {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	t.stopped = true

	for _, timer := range t.timers {
		timer.Stop()
	}
}

// proxy is a program's Env inside the worker: each call goes to the server and waits for its reply.
type proxy struct {
	out     *sender
	mutex   sync.Mutex
	next    int64
	waiting map[int64]chan message
	gone    bool // the server closed the pipe: no reply will come
}

// read hands each reply to the call waiting for it, until the server closes the pipe; then the program
// stops.
func (p *proxy) read(reader *lines, stop context.CancelFunc) {
	for {
		reply, err := reader.next()
		if err != nil {
			p.mutex.Lock()

			p.gone = true
			for id, waiter := range p.waiting {
				close(waiter)
				delete(p.waiting, id)
			}
			p.mutex.Unlock()

			stop()

			return
		}

		p.mutex.Lock()
		waiter := p.waiting[reply.ID]
		delete(p.waiting, reply.ID)
		p.mutex.Unlock()

		if waiter != nil {
			waiter <- reply
		}
	}
}

var errServerGone = errors.New("the server stopped answering")

// ask sends request and waits for its reply's text, or its error.
func (p *proxy) ask(ctx context.Context, request message) (string, error) {
	if err := ctx.Err(); err != nil { // out of time: the server must not start it
		return "", err
	}

	replies := make(chan message, 1)

	p.mutex.Lock()
	if p.gone {
		p.mutex.Unlock()
		return "", errServerGone
	}

	p.next++
	request.ID = p.next
	p.waiting[request.ID] = replies
	p.mutex.Unlock()

	if err := p.out.send(request); err != nil {
		return "", errServerGone
	}

	select {
	case reply, ok := <-replies:
		if !ok {
			return "", errServerGone
		}

		if reply.Failed {
			return "", errors.New(reply.Text)
		}

		return reply.Text, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// env is the Env a program in the worker reaches: names are the functions it can call; any other name
// is asked of the server, which says why it cannot.
func (p *proxy) env(ctx context.Context, global string, names []string) Env {
	return Env{
		Global: global,
		Names:  names,
		Lookup: func(name string) error {
			if slices.Contains(names, name) {
				return nil
			}

			text, err := p.ask(ctx, message{Operation: operationLookup, Name: name})
			switch {
			case err != nil:
				return err
			case text != "":
				return errors.New(text)
			}

			return nil
		},
		Help: func(name string) (string, error) { return p.ask(ctx, message{Operation: operationHelp, Name: name}) },
		Call: func(ctx context.Context, name string, args json.RawMessage) (string, error) {
			return p.ask(ctx, message{Operation: operationCall, Name: name, Args: args})
		},
	}
}
