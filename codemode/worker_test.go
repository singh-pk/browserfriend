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

// startStuck starts a worker on a program stuck under l and returns it, its stdin and its stderr.
func startStuck(t *testing.T, l Limits) (*exec.Cmd, func() error, *bytes.Buffer) {
	t.Helper()
	cmd := worker(t, WorkerCommand).Start()
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	if err := (&sender{w: in}).send(message{Operation: opStart, Version: testVersion, Code: stuck, Limits: &l, Global: "rf", Names: []string{"echo"}}); err != nil {
		t.Fatal(err)
	}
	return cmd, in.Close, &stderr
}

// exited waits up to within for cmd to end and returns its exit code, or fails.
func exited(t *testing.T, cmd *exec.Cmd, within time.Duration) int {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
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
	cmd, closeIn, stderr := startStuck(t, Limits{Time: 10 * time.Minute, Calls: 10, Result: 1000, Parallel: 4})
	time.Sleep(300 * time.Millisecond) // the program is in its regular expression
	closeIn()
	start := time.Now()
	if code := exited(t, cmd, grace+5*time.Second); code != 1 {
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
	l := Limits{Time: 300 * time.Millisecond, Calls: 10, Result: 1000, Parallel: 4}
	start := time.Now()
	cmd, _, stderr := startStuck(t, l) // the pipe stays open
	if code := exited(t, cmd, l.Time+grace+5*time.Second); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if took := time.Since(start); took < l.Time+grace-100*time.Millisecond {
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
	var c counters
	w := worker(t, WorkerCommand)
	w.Version = "0.0.1-old"
	_, err := Isolated(context.Background(), fakeEnv(&c), lim, `return rf.echo({})`, w)
	if err == nil || !strings.Contains(err.Error(), "the server was updated: restart the session") || c.calls.Load() != 0 {
		t.Errorf("%v, %d calls", err, c.calls.Load())
	}
}

// A worker that is not sent a program to start with exits with 2 and says so.
func TestWorkerNeedsAProgram(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"", "hello\n", `{"op":"call"}` + "\n", `{"op":"start","code":"return 1"}` + "\n"} {
		cmd := worker(t, WorkerCommand).Start()
		cmd.Stdin = strings.NewReader(in)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		var ee *exec.ExitError
		if err := cmd.Run(); !errors.As(err, &ee) || ee.ExitCode() != 2 || !strings.Contains(stderr.String(), "no program to run") {
			t.Errorf("%q: %v, %s", in, err, stderr.String())
		}
	}
}

// fakeServer answers a proxy as Isolated would, over pipes: lookup of send says why not, help and
// calls of echo work, fail fails, and hang is never answered (it is sent on hung instead).
func fakeServer(rd *lines, out *sender, hung chan<- message) {
	for {
		m, err := rd.next()
		if err != nil {
			return
		}
		r := message{Operation: opReply, ID: m.ID}
		switch {
		case m.Operation == opLookup && m.Name == "send":
			r.Text = "send is not available"
		case m.Operation == opHelp:
			r.Text = "help for " + m.Name
		case m.Name == "fail":
			r.Text, r.Failed = "it failed", true
		case m.Name == "hang":
			hung <- m
			continue
		case m.Operation == opCall:
			r.Text = string(m.Args)
		}
		out.send(r)
	}
}

// In the worker, a program's Env asks the server over the pipe, and fails cleanly once the server is
// gone.
func TestProxy(t *testing.T) {
	t.Parallel()
	toServer, fromProxy := io.Pipe()
	fromServer, toProxy := io.Pipe()
	hung := make(chan message, 1)
	go fakeServer(newLines(toServer, 0), &sender{w: toProxy}, hung)
	p := &proxy{out: &sender{w: fromProxy}, waiting: map[int64]chan message{}}
	stopped := make(chan struct{})
	go p.read(newLines(fromServer, 0), func() { close(stopped) })
	ctx := context.Background()
	env := p.env(ctx, "rf", []string{"echo"})

	if err := env.Lookup("echo"); err != nil {
		t.Errorf("Lookup(echo) = %v", err)
	}
	if err := env.Lookup("send"); err == nil || err.Error() != "send is not available" {
		t.Errorf("Lookup(send) = %v", err)
	}
	if err := env.Lookup("other"); err != nil {
		t.Errorf("Lookup of a name the server allows = %v", err)
	}
	if h, err := env.Help("echo"); err != nil || h != "help for echo" {
		t.Errorf("Help = %q, %v", h, err)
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
	pr, pw := io.Pipe()
	pr.Close()
	p := &proxy{out: &sender{w: pw}, waiting: map[int64]chan message{}}
	if _, err := p.env(context.Background(), "rf", nil).Call(context.Background(), "echo", nil); !errors.Is(err, errServerGone) {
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
