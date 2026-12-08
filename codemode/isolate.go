package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// A Worker is the command a program runs in: the server binary's hidden codemode-worker command
// (Command), or in tests a test binary that serves it from TestMain. Isolated sets its standard input,
// output and error.
type Worker struct {
	Start func() *exec.Cmd
	// Version is the server's: a worker binary of another version (the server was updated while
	// it serves) refuses to run the program.
	Version string
}

// Command is the Worker that runs executable codemode-worker; version is the server's own
// (server.Version). executable should be the server's real file, not a link an update moves (a
// versioned folder).
func Command(executable, version string) Worker {
	return Worker{Start: func() *exec.Cmd { return exec.Command(executable, WorkerCommand) }, Version: version}
}

// grace is how long past its time limit the server waits for a worker to stop on its own before it
// kills it, and how long a worker outlives the time limit, or the server closing the pipe, before it
// exits on its own.
const grace = 3 * time.Second

// Isolated runs code as Run does, in a worker process: the program and its JSON live there, and only its
// calls run here, on env, at most limits.Parallel at a time. A worker that crashes, runs out of memory,
// outlives the time limit (killed), or writes anything but the protocol gives an Error, and this
// process carries on. Calls are checked here as well (env.Lookup, and limits.Calls), whatever the worker
// asks.
func Isolated(ctx context.Context, env Env, limits Limits, code string, worker Worker) (json.RawMessage, error) {
	if err := checkGlobal(env.Global); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, limits.Time)
	defer cancel()

	command := worker.Start()
	stderr := &stderrLog{}
	command.Stderr = stderr

	stdin, stdout, err := start(command)
	if err != nil {
		return nil, &Error{Msg: "the program could not start: " + err.Error()}
	}

	kill := sync.OnceFunc(func() { command.Process.Kill() })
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

	server := &serverSide{env: env, limits: limits, out: &sender{writer: stdin}, slots: make(chan struct{}, max(1, limits.Parallel))}

	var result json.RawMessage

	// What the worker says is read even when it took no program: one that exits at once may have said
	// why, and that beats the broken pipe the send then gets.
	sendErr := server.out.send(message{Operation: operationStart, Version: worker.Version, Code: code, Limits: &limits, Global: env.Global, Names: env.Names})

	result, err = server.serve(ctx, newLines(stdout, maxLine))
	if err == nil && sendErr != nil {
		err = sendErr
	}

	ctxErr := ctx.Err()

	if err != nil {
		kill()
		cancel() // a call still in flight belongs to a program that is gone
	}

	stdin.Close()
	server.calls.Wait()
	waitOrKill(command, kill)

	var programError *Error
	switch {
	case err == nil:
		return result, nil
	case errors.As(err, &programError):
		return nil, programError
	case errors.Is(ctxErr, context.DeadlineExceeded):
		return nil, timedOut(limits)
	case ctxErr != nil:
		return nil, &Error{Msg: "the program was cancelled"}
	}

	return nil, &Error{Msg: crashed(err, stderr.String(), server.made())}
}

// start starts command with pipes to its standard input and output.
func start(command *exec.Cmd) (io.WriteCloser, io.Reader, error) {
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, nil, err
	}

	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}

	return stdin, stdout, command.Start()
}

// waitOrKill waits for a worker that has sent done, or was killed, to exit; one that lingers a second
// is killed.
func waitOrKill(command *exec.Cmd, kill func()) {
	waited := make(chan error, 1)
	go func() { waited <- command.Wait() }()

	select {
	case <-waited:
	case <-time.After(time.Second):
		kill()
		<-waited
	}
}

// crashed says that a worker ended without a result, and what it said on the way out.
func crashed(err error, stderr string, calls int) string {
	why := lastWords(stderr)
	if why == "" {
		why = err.Error()
	}

	text := "the program crashed: " + strings.TrimRight(why, ".!") + ". "

	switch {
	case calls == 1:
		text += "The call it made before that did run. "
	case calls > 1:
		text += fmt.Sprintf("The %d calls it made before that did run. ", calls)
	}

	return text + "Nothing it returned was kept. Simplify it (no deeply nested values, huge strings or endless recursion) and run it again"
}

// lastWords is what a crashed worker's stderr says went wrong: its fatal error or panic line, else its
// last line.
func lastWords(stderr string) string {
	stderrLines := strings.Split(strings.TrimSpace(stderr), "\n")
	for _, line := range stderrLines {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "fatal error:") || strings.HasPrefix(line, "panic:") {
			return line
		}
	}

	return strings.TrimSpace(stderrLines[len(stderrLines)-1])
}

// serverSide answers one worker's messages.
type serverSide struct {
	env    Env
	limits Limits
	out    *sender
	slots  chan struct{}
	calls  sync.WaitGroup
	mutex  sync.Mutex
	asked  int // calls asked for
}

func (e *serverSide) made() int {
	e.mutex.Lock()
	defer e.mutex.Unlock()

	return e.asked
}

// serve answers the worker until it is done, and returns its result.
func (e *serverSide) serve(ctx context.Context, reader *lines) (json.RawMessage, error) {
	for {
		received, err := reader.next()
		if err != nil {
			if errors.Is(err, errGarbled) {
				return nil, err
			}

			return nil, fmt.Errorf("it ended without a result (%v)", err)
		}

		switch received.Operation {
		case operationDone:
			if received.Failed {
				return nil, &Error{Msg: received.Text}
			}

			if len(received.Text) > e.limits.Result {
				return nil, overResult(e.limits)
			}

			if !json.Valid([]byte(received.Text)) {
				return nil, fmt.Errorf("%w: a result that is not JSON", errGarbled)
			}

			return json.RawMessage(received.Text), nil
		case operationLookup:
			text := ""
			if err := e.env.Lookup(received.Name); err != nil {
				text = err.Error()
			}

			e.reply(received.ID, text, nil)
		case operationHelp:
			text, err := e.env.Help(received.Name)
			e.reply(received.ID, text, err)
		case operationCall:
			e.call(ctx, received)
		default:
			return nil, fmt.Errorf("%w: a message %q", errGarbled, received.Operation)
		}
	}
}

// call runs the call the worker asks for, at most limits.Parallel at a time, unless the program's
// allowance or time is spent.
func (e *serverSide) call(ctx context.Context, request message) {
	if err := e.count(request.Name); err != nil {
		e.reply(request.ID, "", err)
		return
	}

	e.calls.Go(func() {
		select {
		case e.slots <- struct{}{}:
		case <-ctx.Done():
			e.reply(request.ID, "", ctx.Err())
			return
		}

		defer func() { <-e.slots }()

		if err := ctx.Err(); err != nil { // the time ran out while it waited its turn
			e.reply(request.ID, "", err)
			return
		}

		text, err := e.env.Call(ctx, request.Name, request.Args)
		e.reply(request.ID, text, err)
	})
}

// count takes a call from the program's allowance after checking that name is a function a program can
// call, whatever the worker checked.
func (e *serverSide) count(name string) error {
	if err := e.env.Lookup(name); err != nil {
		return err
	}

	e.mutex.Lock()
	defer e.mutex.Unlock()

	if e.asked >= e.limits.Calls {
		return fmt.Errorf("the program would make more than %d calls: split the work across programs", e.limits.Calls)
	}

	e.asked++

	return nil
}

// reply answers message id; a worker that is gone no longer hears it.
func (e *serverSide) reply(id int64, text string, err error) {
	answer := message{Operation: operationReply, ID: id, Text: text}
	if err != nil {
		answer.Text, answer.Failed = err.Error(), true
	}

	e.out.send(answer)
}

// stderrLog keeps the start of what a worker writes to stderr (where a fatal error says why) and its
// last lines, and drops the middle: a crash can print megabytes of goroutine stacks.
type stderrLog struct {
	mutex sync.Mutex
	head  []byte
	tail  []byte
}

const stderrKeep = 4 << 10

func (l *stderrLog) Write(data []byte) (int, error) {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	written := len(data)

	if room := stderrKeep - len(l.head); room > 0 {
		take := min(room, len(data))
		l.head = append(l.head, data[:take]...)
		data = data[take:]
	}

	l.tail = append(l.tail, data...)
	if len(l.tail) > stderrKeep {
		l.tail = l.tail[len(l.tail)-stderrKeep:]
	}

	return written, nil
}

func (l *stderrLog) String() string {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	return string(l.head) + string(l.tail)
}
