package codemode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"sync/atomic"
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
	if err := (&sender{w: in}).send(message{Op: opStart, Version: testVersion, Code: stuck, Limits: &l, Global: "rf", Names: []string{"echo"}}); err != nil {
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

// A worker whose engine is gone (the pipe closed) exits soon after, even while its program is stuck
// where nothing interrupts it.
func TestWorkerExitsWhenTheEngineGoes(t *testing.T) {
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
	if !strings.Contains(stderr.String(), "the engine closed the pipe") {
		t.Errorf("stderr: %s", stderr)
	}
}

// A stuck worker exits by itself grace past its time limit, whatever its engine does.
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

// A worker binary of another version than the engine (the engine was updated while it serves) refuses
// the program and says to restart.
func TestWorkerRefusesAnotherVersion(t *testing.T) {
	t.Parallel()
	var calls, running, peak atomic.Int32
	w := worker(t, WorkerCommand)
	w.Version = "0.0.1-old"
	_, err := Isolated(context.Background(), fakeEnv(&calls, &running, &peak), lim, `return rf.echo({})`, w)
	if err == nil || !strings.Contains(err.Error(), "the engine was updated: restart the session") || calls.Load() != 0 {
		t.Errorf("%v, %d calls", err, calls.Load())
	}
}

// The limits travel to the worker under fixed names.
func TestLimitsWireNames(t *testing.T) {
	t.Parallel()
	b, _ := json.Marshal(Limits{Time: time.Second, Calls: 2, Result: 3, Parallel: 4})
	if string(b) != `{"time_ns":1000000000,"calls":2,"result":3,"parallel":4}` {
		t.Errorf("%s", b)
	}
}

// Once the time is up, the engine runs none of the calls still waiting their turn in a batch.
func TestIsolatedNoCallsAfterTheTimeLimit(t *testing.T) {
	t.Parallel()
	var calls, running, peak, late atomic.Int32
	env := fakeEnv(&calls, &running, &peak)
	inner := env.Call
	env.Call = func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		if ctx.Err() != nil {
			late.Add(1)
		}
		return inner(ctx, name, args)
	}
	l := Limits{Time: 300 * time.Millisecond, Calls: 100, Result: 1000, Parallel: 1}
	// The batch may still return, its late calls as errors, before the program is stopped.
	Isolated(context.Background(), env, l, `const r = []; for (let i = 0; i < 50; i++) r.push(["slow", {}]); return rf.batch(r).length`, worker(t, WorkerCommand))
	if late.Load() != 0 || calls.Load() >= 50 {
		t.Errorf("%d of %d calls ran after the time limit", late.Load(), calls.Load())
	}
	// The same in this process.
	late.Store(0)
	calls.Store(0)
	Run(context.Background(), env, l, `const r = []; for (let i = 0; i < 50; i++) r.push(["slow", {}]); return rf.batch(r).length`)
	if late.Load() != 0 {
		t.Errorf("in this process: %d of %d calls ran after the time limit", late.Load(), calls.Load())
	}
}

// Arguments are counted as the pipe writes them (< as <, a CJK character as 3 bytes, a control
// character as \u0001): over the cap they are refused with a clear error, never a broken worker.
func TestArgsCountedAsWritten(t *testing.T) {
	t.Parallel()
	l := lim
	l.Time = time.Minute
	for code, want := range map[string]string{
		"return rf.echo({s: '<'.repeat(3e6)}).s.length":       "echo: arguments are over 4 MB",
		"return rf.echo({s: '中'.repeat(3e6)}).s.length":       "echo: arguments are over 4 MB",
		"return rf.echo({s: '\\u0001'.repeat(2e6)}).s.length": "echo: arguments are over 4 MB",
		"return rf.echo({s: '\\u2028'.repeat(1e6)}).s.length": "echo: arguments are over 4 MB",
		"return rf.echo({s: '<'.repeat(6e5)}).s.length":       "600000",
		"return rf.echo({s: '中'.repeat(1e6)}).s.length":       "1000000",
	} {
		out, err := isolated(t, l, code)
		if got := out + errString(err); !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %q", code, got, want)
		}
		inOut, inErr := runCode(t, code)
		if inOut != out || errString(inErr) != errString(err) {
			t.Errorf("%s: in a worker %s %v, in this process %s %v", code, out, err, inOut, inErr)
		}
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
