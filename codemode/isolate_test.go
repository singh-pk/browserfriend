package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for the server binary: run as a worker, it serves one program
// (or, for the tests of a worker gone wrong, misbehaves on purpose).
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case WorkerCommand:
			os.Exit(Serve(os.Stdin, os.Stdout, testVersion, os.Exit))
		case "worker-hangs": // reads the program and never answers
			newLines(os.Stdin, 0).next()
			time.Sleep(time.Hour)
		case "worker-garbles":
			fmt.Println("hello from a worker that prints")
			os.Exit(0)
		case "worker-panics":
			panic("worker broke")
		case "worker-rogue": // asks for an action the program could not reach, and returns the answer
			rd := newLines(os.Stdin, 0)
			rd.next()
			out := &sender{w: os.Stdout}
			out.send(message{Op: opCall, ID: 1, Name: "send", Args: json.RawMessage(`{}`)})
			r, _ := rd.next()
			b, _ := json.Marshal(r.Text)
			out.send(message{Op: opDone, Text: string(b)})
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

// testVersion is the server version this test binary's worker serves.
const testVersion = "0.0.0-test"

// worker is a Worker that runs this test binary with args.
func worker(t testing.TB, args ...string) Worker {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Worker{Start: func() *exec.Cmd { return exec.Command(exe, args...) }, Version: testVersion}
}

func isolated(t *testing.T, l Limits, code string) (string, error) {
	t.Helper()
	var calls, running, peak atomic.Int32
	out, err := Isolated(context.Background(), fakeEnv(&calls, &running, &peak), l, code, worker(t, WorkerCommand))
	return string(out), err
}

// A program in a worker gives what it gives in this process: results, errors with their lines, the
// limits, and refusals.
func TestIsolatedMatchesRun(t *testing.T) {
	t.Parallel()
	for _, code := range []string{
		`return rf.echo({a: 1, b: [1, 2]})`,
		`return await rf.echo({})`,
		`rf.echo()`,
		`return rf.text()`,
		`return {s: "<b> & \u2028 é", n: [1.5, -0, 1e21]}`,
		`try { rf.fail({}) } catch (e) { return e.message }`,
		`return rf.help("send")`,
		`return Object.keys(rf).length`,
		`return "send" in rf`,
		"return rf.send({})",
		"const a = 1;\nreturn rf.fail({id: 2})",
		"return rf.nope()",
		"return {",
		"\n\nreturn x.y",
		"return 'x'.repeat(2000)",
		"for (let i = 0; i < 11; i++) rf.echo({})",
		"return require('fs')",
	} {
		want, wantErr := runCode(t, code)
		got, err := isolated(t, lim, code)
		if got != want || fmt.Sprint(err) != fmt.Sprint(wantErr) {
			t.Errorf("%q: in a worker %s, %v; in this process %s, %v", code, got, err, want, wantErr)
		}
	}
}

// rf.batch runs its calls here, at most Parallel at a time, while the worker waits for all of them.
func TestIsolatedBatch(t *testing.T) {
	t.Parallel()
	var calls, running, peak atomic.Int32
	l := lim
	l.Calls = 100
	out, err := Isolated(context.Background(), fakeEnv(&calls, &running, &peak), l,
		`return rf.batch([["echo", {i: 0}], ["fail", {}], ["send", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow", {}]])`, worker(t, WorkerCommand))
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(out, &got); err != nil || len(got) != 9 || got[1]["error"] != "it failed: bad id" || !strings.Contains(got[2]["error"].(string), "not available") {
		t.Fatalf("%s %v", out, err)
	}
	if calls.Load() != 8 || peak.Load() > 4 || peak.Load() < 2 {
		t.Errorf("calls %d, peak %d running at once (want 8, at most 4)", calls.Load(), peak.Load())
	}
}

// What would crash or hang the server ends the worker instead: a stack overflow in a built-in, a value
// nested too deeply to write, a gigabyte string, endless recursion. Each is an Error, and the next
// program runs as usual.
func TestIsolatedSurvives(t *testing.T) {
	t.Parallel()
	l := lim
	l.Time = time.Minute
	// Five million arrays nested in each other take more memory than a worker may hold; two hundred thousand do not.
	const huge, deep = "let a = []; for (let i = 0; i < 5e6; i++) a = [a]; ", "let a = []; for (let i = 0; i < 2e5; i++) a = [a]; "
	for code, want := range map[string]string{
		huge + "return a.flat(Infinity).length":    "the program crashed: fatal error: the program used more than 512 MB of memory",
		huge + "return a":                          "the program crashed: fatal error: the program used more than 512 MB of memory",
		deep + "return String(a)":                  "the program crashed: fatal error: stack overflow",
		deep + "return a":                          "over the 1 KB limit",
		deep + "return rf.echo({a})":               "echo: arguments cannot be turned into JSON: objects or arrays nest more than 1000 deep",
		"return rf.echo({s: 'x'.repeat(5e6)})":     "echo: arguments are over 4 MB",
		`return "x".repeat(1 << 30).length`:        "the program crashed", // over the memory limit, or the race detector's allocator gives up first
		"function f(n) { return f(n + 1) }; f(0)":  "RangeError: calls nest more than 5000 deep",
		"const a = []; a[0] = a; return a":         "the returned value cannot be turned into JSON",
		"rf.echo({}); rf.echo({}); return x.y.z()": "ReferenceError",
	} {
		start := time.Now()
		_, err := isolated(t, l, code)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}
		t.Logf("%s: %v in %s", code, err, time.Since(start).Round(time.Millisecond))
		if out, err := isolated(t, l, "return rf.echo({ok: true})"); err != nil || out != `{"ok":true}` {
			t.Errorf("after %s: %s %v", code, out, err)
		}
	}
}

// The time limit holds: the worker stops a program that runs on, and one that stops answering is killed
// soon after; a cancelled caller kills it at once.
func TestIsolatedTimeLimit(t *testing.T) {
	t.Parallel()
	var calls, running, peak atomic.Int32
	env := fakeEnv(&calls, &running, &peak)
	l := lim
	l.Time = 300 * time.Millisecond
	start := time.Now()
	if _, err := Isolated(context.Background(), env, l, `while (true) {}`, worker(t, WorkerCommand)); err == nil || !strings.Contains(err.Error(), "ran out of time (300ms)") || time.Since(start) > 2*time.Second {
		t.Errorf("loop: %v after %s", err, time.Since(start))
	}
	start = time.Now()
	if _, err := Isolated(context.Background(), env, l, `return 1`, worker(t, "worker-hangs")); err == nil || !strings.Contains(err.Error(), "ran out of time") || time.Since(start) > l.Time+grace+2*time.Second {
		t.Errorf("hung worker: %v after %s", err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	start = time.Now()
	if _, err := Isolated(ctx, env, lim, `while (true) {}`, worker(t, WorkerCommand)); err == nil || !strings.Contains(err.Error(), "cancelled") || time.Since(start) > 2*time.Second {
		t.Errorf("cancelled: %v after %s", err, time.Since(start))
	}
}

// A worker that goes wrong is an Error: one that panics, prints, cannot start, or asks for what a program
// cannot call (the server checks every call itself).
func TestIsolatedWorkerGoneWrong(t *testing.T) {
	t.Parallel()
	var calls, running, peak atomic.Int32
	env := fakeEnv(&calls, &running, &peak)
	for args, want := range map[string]string{
		"worker-panics":  "the program crashed: panic: worker broke",
		"worker-garbles": "not the protocol",
	} {
		if _, err := Isolated(context.Background(), env, lim, `return 1`, worker(t, args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
	out, err := Isolated(context.Background(), env, lim, `return 1`, worker(t, "worker-rogue"))
	if err != nil || !strings.Contains(string(out), "not available") || calls.Load() != 0 {
		t.Errorf("rogue worker: %s %v, %d calls ran", out, err, calls.Load())
	}
	if _, err := Isolated(context.Background(), env, lim, `return 1`, Command("/nonexistent/server", testVersion)); err == nil || !strings.Contains(err.Error(), "could not start") {
		t.Errorf("no worker: %v", err)
	}
}

// Starting a worker costs a few tens of milliseconds a program (the test binary here; go test -v shows it).
func TestIsolatedOverhead(t *testing.T) {
	t.Parallel()
	const n = 10
	var calls, running, peak atomic.Int32
	env := fakeEnv(&calls, &running, &peak)
	measure := func(run func() error) time.Duration {
		start := time.Now()
		for range n {
			if err := run(); err != nil {
				t.Fatal(err)
			}
		}
		return time.Since(start) / n
	}
	in := measure(func() error { _, err := Run(context.Background(), env, lim, `return rf.echo({a: 1})`); return err })
	out := measure(func() error {
		_, err := Isolated(context.Background(), env, lim, `return rf.echo({a: 1})`, worker(t, WorkerCommand))
		return err
	})
	t.Logf("a program takes %s in this process, %s in a worker: %s to start one", in, out, out-in)
	if out > 5*time.Second { // only a sanity bound: the race detector and the memory-heavy tests beside it slow it down
		t.Errorf("a program in a worker takes %s", out)
	}
}
