package codemode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// stuck backtracks for longer than any test runs, and nothing interrupts it.
const stuck = "return /(a+)+$/.test('a'.repeat(60) + 'b')"

// startStuck starts a worker on a program stuck under limits and returns it, its stdin and its stderr.
func startStuck(t *testing.T, limits Limits) (*exec.Cmd, func() error, *bytes.Buffer) {
	t.Helper()
	command := worker(t, WorkerCommand).Start()

	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer

	command.Stderr = &stderr

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { command.Process.Kill() })

	if err := (&sender{writer: in}).send(message{Operation: operationStart, Version: testVersion, Code: stuck, Limits: &limits, Global: "rf", Names: []string{"echo"}}); err != nil {
		t.Fatal(err)
	}

	return command, in.Close, &stderr
}

// exited waits up to within for command to end and returns its exit code, or fails.
func exited(t *testing.T, command *exec.Cmd, within time.Duration) int {
	t.Helper()

	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	select {
	case err := <-done:
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			return exitError.ExitCode()
		}

		return 0
	case <-time.After(within):
		t.Fatalf("the worker still runs %s later", within)
		return -1
	}
}

// A worker whose server is gone (the pipe closed) exits soon after, even while its program is stuck
// where nothing interrupts it.
func TestWorkerExitsWhenTheServerGoes(t *testing.T) {
	t.Parallel()
	command, closeIn, stderr := startStuck(t, Limits{Time: 10 * time.Minute, Calls: 10, Result: 1000, Parallel: 4})

	time.Sleep(300 * time.Millisecond) // the program is in its regular expression
	closeIn()

	start := time.Now()

	if code := exited(t, command, grace+5*time.Second); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}

	if took := time.Since(start); took < grace-100*time.Millisecond {
		t.Errorf("exited %s after the pipe closed, before the grace (%s)", took, grace)
	}

	if !strings.Contains(stderr.String(), "the server closed the pipe") {
		t.Errorf("stderr: %s", stderr)
	}
}

// A stuck worker exits by itself grace past its time limit, whatever its server does.
func TestWorkerExitsPastItsTimeLimit(t *testing.T) {
	t.Parallel()
	limits := Limits{Time: 300 * time.Millisecond, Calls: 10, Result: 1000, Parallel: 4}

	start := time.Now()
	command, _, stderr := startStuck(t, limits) // the pipe stays open

	if code := exited(t, command, limits.Time+grace+5*time.Second); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}

	if took := time.Since(start); took < limits.Time+grace-100*time.Millisecond {
		t.Errorf("exited after %s, before the time limit and grace", took)
	}

	if !strings.Contains(stderr.String(), "outlived its time limit") {
		t.Errorf("stderr: %s", stderr)
	}
}

// A worker binary of another version than the server (the server was updated while it serves) refuses
// the program and says to restart.
func TestWorkerRefusesAnotherVersion(t *testing.T) {
	t.Parallel()

	var counts counters

	testWorker := worker(t, WorkerCommand)
	testWorker.Version = "0.0.1-old"

	_, err := Isolated(context.Background(), fakeEnv(&counts), testLimits, `return rf.echo({})`, testWorker)
	if err == nil || !strings.Contains(err.Error(), "the server was updated: restart the session") || counts.calls.Load() != 0 {
		t.Errorf("%v, %d calls", err, counts.calls.Load())
	}
}

// A worker that is not sent a program to start with exits with 2 and says so.
func TestWorkerNeedsAProgram(t *testing.T) {
	t.Parallel()

	for _, in := range []string{"", "hello\n", `{"op":"call"}` + "\n", `{"op":"start","code":"return 1"}` + "\n"} {
		command := worker(t, WorkerCommand).Start()
		command.Stdin = strings.NewReader(in)

		var stderr bytes.Buffer

		command.Stderr = &stderr

		var exitError *exec.ExitError
		if err := command.Run(); !errors.As(err, &exitError) || exitError.ExitCode() != 2 || !strings.Contains(stderr.String(), "no program to run") {
			t.Errorf("%q: %v, %s", in, err, stderr.String())
		}
	}
}

// fakeServer answers a proxy as Isolated would, over pipes: lookup of send says why not, help and
// calls of echo work, fail fails, and hang is never answered (it is sent on hung instead).
func fakeServer(reader *lines, out *sender, hung chan<- message) {
	for {
		received, err := reader.next()
		if err != nil {
			return
		}

		reply := message{Operation: operationReply, ID: received.ID}
		switch {
		case received.Operation == operationLookup && received.Name == "send":
			reply.Text = "send is not available"
		case received.Operation == operationHelp:
			reply.Text = "help for " + received.Name
		case received.Name == "fail":
			reply.Text, reply.Failed = "it failed", true
		case received.Name == "hang":
			hung <- received
			continue
		case received.Operation == operationCall:
			reply.Text = string(received.Args)
		}

		out.send(reply)
	}
}

// In the worker, a program's Env asks the server over the pipe, and fails cleanly once the server is
// gone.
func TestProxy(t *testing.T) {
	t.Parallel()

	toServer, fromProxy := io.Pipe()
	fromServer, toProxy := io.Pipe()

	hung := make(chan message, 1)
	go fakeServer(newLines(toServer, 0), &sender{writer: toProxy}, hung)

	server := &proxy{out: &sender{writer: fromProxy}, waiting: map[int64]chan message{}}
	stopped := make(chan struct{})

	go server.read(newLines(fromServer, 0), func() { close(stopped) })

	ctx := context.Background()
	env := server.env(ctx, "rf", []string{"echo"})

	if err := env.Lookup("echo"); err != nil {
		t.Errorf("Lookup(echo) = %v", err)
	}

	if err := env.Lookup("send"); err == nil || err.Error() != "send is not available" {
		t.Errorf("Lookup(send) = %v", err)
	}

	if err := env.Lookup("other"); err != nil {
		t.Errorf("Lookup of a name the server allows = %v", err)
	}

	if help, err := env.Help("echo"); err != nil || help != "help for echo" {
		t.Errorf("Help = %q, %v", help, err)
	}

	if out, err := env.Call(ctx, "echo", json.RawMessage(`{"a":1}`)); err != nil || out != `{"a":1}` {
		t.Errorf("Call(echo) = %s, %v", out, err)
	}

	if _, err := env.Call(ctx, "fail", nil); err == nil || err.Error() != "it failed" {
		t.Errorf("Call(fail) = %v", err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	if _, err := env.Call(cancelled, "echo", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Call out of time = %v", err)
	}

	// A call in flight when the server goes, and any call after, ends with errServerGone.
	waiting := make(chan error, 1)

	go func() { _, err := env.Call(ctx, "hang", nil); waiting <- err }()

	<-hung
	toProxy.Close()
	<-stopped

	if err := <-waiting; !errors.Is(err, errServerGone) {
		t.Errorf("call in flight = %v", err)
	}

	if _, err := env.Call(ctx, "echo", nil); !errors.Is(err, errServerGone) {
		t.Errorf("call after = %v", err)
	}

	if err := env.Lookup("other"); !errors.Is(err, errServerGone) {
		t.Errorf("Lookup after = %v", err)
	}
}

// A call that cannot be sent (the pipe to the server is closed) fails as the server being gone.
func TestProxySendFails(t *testing.T) {
	t.Parallel()

	pipeReader, pipeWriter := io.Pipe()
	pipeReader.Close()

	server := &proxy{out: &sender{writer: pipeWriter}, waiting: map[int64]chan message{}}
	if _, err := server.env(context.Background(), "rf", nil).Call(context.Background(), "echo", nil); !errors.Is(err, errServerGone) {
		t.Errorf("Call = %v", err)
	}
}

// Once Serve returns, no exit timer fires, set before or after. (That they fire is in the tests above.)
func TestExitTimersStop(t *testing.T) {
	t.Parallel()

	codes := make(chan int, 2)
	timers := &exitTimers{exit: func(code int) { codes <- code }}

	timers.after(5*time.Millisecond, "set before stop")
	timers.stop()
	timers.after(time.Millisecond, "set after stop")
	time.Sleep(30 * time.Millisecond)

	if len(codes) != 0 {
		t.Errorf("%d timers fired after stop", len(codes))
	}
}
