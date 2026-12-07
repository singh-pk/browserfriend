package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// A Worker is the command a program runs in: the engine binary's hidden codemode-worker command
// (Command), or in tests a test binary that serves it from TestMain. Isolated sets its standard input,
// output and error.
type Worker struct {
	Start func() *exec.Cmd
	// Version is the serving engine's: a worker binary of another version (the engine was updated while
	// it serves) refuses to run the program.
	Version string
}

// Command is the Worker that runs exe codemode-worker; version is the engine's own (server.Version).
// exe should be the engine's real file, not a link an update moves (engine/current).
func Command(exe, version string) Worker {
	return Worker{Start: func() *exec.Cmd { return exec.Command(exe, WorkerCommand) }, Version: version}
}

// grace is how long past its time limit the engine waits for a worker to stop on its own before it
// kills it, and how long a worker outlives the time limit, or the engine closing the pipe, before it
// exits on its own.
const grace = 3 * time.Second

// Isolated runs code as Run does, in a worker process: the program and its JSON live there, and only its
// calls run here, on env, at most lim.Parallel at a time. A worker that crashes, runs out of memory,
// outlives the time limit (killed), or writes anything but the protocol gives an Error, and this
// process carries on. Calls are checked here as well (env.Lookup, and lim.Calls), whatever the worker
// asks.
func Isolated(ctx context.Context, env Env, lim Limits, code string, w Worker) (json.RawMessage, error) {
	if err := checkGlobal(env.Global); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lim.Time)
	defer cancel()
	cmd := w.Start()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, &Error{Msg: "the program could not start: " + err.Error()}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, &Error{Msg: "the program could not start: " + err.Error()}
	}
	stderr := &stderrLog{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, &Error{Msg: "the program could not start: " + err.Error()}
	}
	e := &engineSide{env: env, lim: lim, out: &sender{w: stdin}, sem: make(chan struct{}, max(1, lim.Parallel))}
	kill := sync.OnceFunc(func() { cmd.Process.Kill() })
	// At the time limit the worker stops the program itself and says so; past the grace it is killed. A
	// caller that gives up has it killed at once.
	stopWatch := context.AfterFunc(ctx, func() {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			time.AfterFunc(grace, kill)
			return
		}
		kill()
	})
	defer stopWatch()

	var res json.RawMessage
	err = e.out.send(message{Op: opStart, Version: w.Version, Code: code, Limits: &lim, Global: env.Global, Names: env.Names})
	if err == nil {
		res, err = e.serve(ctx, newLines(stdout, maxLine))
	}
	ctxErr := ctx.Err()
	if err != nil {
		kill()
		cancel() // a call still in flight belongs to a program that is gone
	}
	stdin.Close()
	e.calls.Wait()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	select {
	case <-waited:
	case <-time.After(time.Second): // done was sent: the worker only has to exit
		kill()
		<-waited
	}
	var pe *Error
	switch {
	case err == nil:
		return res, nil
	case errors.As(err, &pe):
		return nil, pe
	case errors.Is(ctxErr, context.DeadlineExceeded):
		return nil, timedOut(lim)
	case ctxErr != nil:
		return nil, &Error{Msg: "the program was cancelled"}
	}
	return nil, &Error{Msg: crashed(err, stderr.String(), e.made())}
}

// crashed says that a worker ended without a result, and what it said on the way out.
func crashed(err error, stderr string, calls int) string {
	why := lastWords(stderr)
	if why == "" {
		why = err.Error()
	}
	msg := "the program crashed: " + strings.TrimRight(why, ".!") + ". "
	switch {
	case calls == 1:
		msg += "The call it made before that did run. "
	case calls > 1:
		msg += fmt.Sprintf("The %d calls it made before that did run. ", calls)
	}
	return msg + "Nothing it returned was kept. Simplify it (no deeply nested values, huge strings or endless recursion) and run it again"
}

// lastWords is what a crashed worker's stderr says went wrong: its fatal error or panic line, else its
// last line.
func lastWords(stderr string) string {
	ls := strings.Split(strings.TrimSpace(stderr), "\n")
	for _, l := range ls {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "fatal error:") || strings.HasPrefix(l, "panic:") {
			return l
		}
	}
	return strings.TrimSpace(ls[len(ls)-1])
}

// engineSide answers one worker's messages.
type engineSide struct {
	env   Env
	lim   Limits
	out   *sender
	sem   chan struct{}
	calls sync.WaitGroup
	mu    sync.Mutex
	n     int // calls asked for
}

func (e *engineSide) made() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.n
}

// serve answers the worker until it is done, and returns its result.
func (e *engineSide) serve(ctx context.Context, rd *lines) (json.RawMessage, error) {
	for {
		m, err := rd.next()
		if err != nil {
			if errors.Is(err, errGarbled) {
				return nil, err
			}
			return nil, fmt.Errorf("it ended without a result (%v)", err)
		}
		switch m.Op {
		case opDone:
			if m.Failed {
				return nil, &Error{Msg: m.Text}
			}
			if len(m.Text) > e.lim.Result {
				return nil, overResult(e.lim)
			}
			if !json.Valid([]byte(m.Text)) {
				return nil, fmt.Errorf("%w: a result that is not JSON", errGarbled)
			}
			return json.RawMessage(m.Text), nil
		case opLookup:
			text := ""
			if err := e.env.Lookup(m.Name); err != nil {
				text = err.Error()
			}
			e.reply(m.ID, text, nil)
		case opHelp:
			text, err := e.env.Help(m.Name)
			e.reply(m.ID, text, err)
		case opCall:
			if err := e.count(m.Name); err != nil {
				e.reply(m.ID, "", err)
				continue
			}
			e.calls.Add(1)
			go func() {
				defer e.calls.Done()
				select {
				case e.sem <- struct{}{}:
				case <-ctx.Done():
					e.reply(m.ID, "", ctx.Err())
					return
				}
				defer func() { <-e.sem }()
				if err := ctx.Err(); err != nil { // the time ran out while it waited its turn
					e.reply(m.ID, "", err)
					return
				}
				text, err := e.env.Call(ctx, m.Name, m.Args)
				e.reply(m.ID, text, err)
			}()
		default:
			return nil, fmt.Errorf("%w: a message %q", errGarbled, m.Op)
		}
	}
}

// count takes a call from the program's allowance after checking that name is a function a program can
// call, whatever the worker checked.
func (e *engineSide) count(name string) error {
	if err := e.env.Lookup(name); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.n >= e.lim.Calls {
		return fmt.Errorf("the program would make more than %d calls: split the work across programs", e.lim.Calls)
	}
	e.n++
	return nil
}

// reply answers message id; a worker that is gone no longer hears it.
func (e *engineSide) reply(id int64, text string, err error) {
	m := message{Op: opReply, ID: id, Text: text}
	if err != nil {
		m.Text, m.Failed = err.Error(), true
	}
	e.out.send(m)
}

// stderrLog keeps the start of what a worker writes to stderr (where a fatal error says why) and its
// last lines, and drops the middle: a crash can print megabytes of goroutine stacks.
type stderrLog struct {
	mu   sync.Mutex
	head []byte
	tail []byte
}

const stderrKeep = 4 << 10

func (l *stderrLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := len(p)
	if room := stderrKeep - len(l.head); room > 0 {
		take := min(room, len(p))
		l.head = append(l.head, p[:take]...)
		p = p[take:]
	}
	l.tail = append(l.tail, p...)
	if len(l.tail) > stderrKeep {
		l.tail = l.tail[len(l.tail)-stderrKeep:]
	}
	return n, nil
}

func (l *stderrLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.head) + string(l.tail)
}
