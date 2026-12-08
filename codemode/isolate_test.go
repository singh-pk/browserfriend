package codemode

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// A program in a worker gives exactly what it gives in this process: results, errors with their
// lines, the limits, and refusals.
func TestIsolatedMatchesRun(t *testing.T) {
	t.Parallel()
	testWorker := worker(t, WorkerCommand)

	for _, program := range programs {
		want, wantErr := Run(context.Background(), fakeEnv(&counters{}), testLimits, program.code)

		got, err := Isolated(context.Background(), fakeEnv(&counters{}), testLimits, program.code, testWorker)
		if string(got) != string(want) || fmt.Sprint(err) != fmt.Sprint(wantErr) {
			t.Errorf("%q: in a worker %s, %v; in this process %s, %v", program.code, got, err, want, wantErr)
		}
	}
}

// rf.batch runs its calls here, at most Parallel at a time, while the worker waits for all of them.
func TestIsolatedBatch(t *testing.T) {
	t.Parallel()
	checkBatch(t, inWorker(t))
}

// Once the time is up, the server runs none of the calls still waiting their turn in a batch.
func TestIsolatedNoCallsAfterTheTimeLimit(t *testing.T) {
	t.Parallel()
	checkNoLateCalls(t, inWorker(t))
}

// A worker uses the global it is given, and a global no program could use is refused before a worker
// starts.
func TestIsolatedGlobal(t *testing.T) {
	t.Parallel()

	env := fakeEnv(&counters{})
	env.Global = "ex"
	testWorker := worker(t, WorkerCommand)

	if out, err := Isolated(context.Background(), env, testLimits, `return [Object.keys(ex).length > 0, typeof rf]`, testWorker); err != nil || string(out) != `[true,"undefined"]` {
		t.Errorf("a worker uses the global it is given: %s %v", out, err)
	}

	testWorker.Start = nil // it must not be needed

	for _, bad := range badGlobals {
		env.Global = bad
		if _, err := Isolated(context.Background(), env, testLimits, `return 1`, testWorker); err == nil || !strings.Contains(err.Error(), "not a free JavaScript name") {
			t.Errorf("global %q accepted by a worker: %v", bad, err)
		}
	}
}

// What the program gets wrong in a worker is an Error, and the next program runs as usual.
func TestIsolatedSurvives(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.Time = time.Minute

	const deep = "let a = []; for (let i = 0; i < 2e5; i++) a = [a]; "

	for code, want := range map[string]string{
		deep + "return a":                          "over the 1 KB limit",
		deep + "return rf.echo({a})":               "echo: arguments cannot be turned into JSON: objects or arrays nest more than 1000 deep",
		"return rf.echo({s: 'x'.repeat(5e6)})":     "echo: arguments are over 4 MB",
		"function f(n) { return f(n + 1) }; f(0)":  "RangeError: calls nest more than 5000 deep",
		"const a = []; a[0] = a; return a":         "the returned value cannot be turned into JSON",
		"rf.echo({}); rf.echo({}); return x.y.z()": "ReferenceError",
	} {
		if _, err := isolated(t, limits, code); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}

		if out, err := isolated(t, limits, "return rf.echo({ok: true})"); err != nil || out != `{"ok":true}` {
			t.Errorf("after %s: %s %v", code, out, err)
		}
	}
}

// Arguments are counted as the pipe writes them (< as \u003c, a CJK character as 3 bytes, a control
// character as \u0001): over the cap they are refused with a clear error, never a broken worker.
func TestArgsCountedAsWritten(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.Time = time.Minute

	for code, want := range map[string]string{
		"return rf.echo({s: '<'.repeat(3e6)}).s.length":       "echo: arguments are over 4 MB",
		"return rf.echo({s: '中'.repeat(3e6)}).s.length":       "echo: arguments are over 4 MB",
		"return rf.echo({s: '\\u0001'.repeat(2e6)}).s.length": "echo: arguments are over 4 MB",
		"return rf.echo({s: '\\u2028'.repeat(1e6)}).s.length": "echo: arguments are over 4 MB",
		"return rf.echo({s: '<'.repeat(6e5)}).s.length":       "600000",
		"return rf.echo({s: '中'.repeat(1e6)}).s.length":       "1000000",
	} {
		out, err := isolated(t, limits, code)
		if got := out + errString(err); !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %q", code, got, want)
		}

		inOut, inErr := runCode(t, code)
		if inOut != out || errString(inErr) != errString(err) {
			t.Errorf("%s: in a worker %s %v, in this process %s %v", code, out, err, inOut, inErr)
		}
	}
}

// The time limit holds: the worker stops a program that runs on, and one that stops answering is killed
// soon after; a cancelled caller kills it at once.
func TestIsolatedTimeLimit(t *testing.T) {
	t.Parallel()

	env := fakeEnv(&counters{})
	limits := testLimits
	limits.Time = 300 * time.Millisecond

	start := time.Now()
	if _, err := Isolated(context.Background(), env, limits, `while (true) {}`, worker(t, WorkerCommand)); err == nil || !strings.Contains(err.Error(), "ran out of time (300ms)") || time.Since(start) > 2*time.Second {
		t.Errorf("loop: %v after %s", err, time.Since(start))
	}

	start = time.Now()
	if _, err := Isolated(context.Background(), env, limits, `return 1`, worker(t, "worker-hangs")); err == nil || !strings.Contains(err.Error(), "ran out of time") || time.Since(start) > limits.Time+grace+2*time.Second {
		t.Errorf("hung worker: %v after %s", err, time.Since(start))
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)

	start = time.Now()
	if _, err := Isolated(ctx, env, testLimits, `while (true) {}`, worker(t, WorkerCommand)); err == nil || !strings.Contains(err.Error(), "cancelled") || time.Since(start) > 2*time.Second {
		t.Errorf("cancelled: %v after %s", err, time.Since(start))
	}
}

// A worker that goes wrong is an Error: one that panics, prints, cannot start, or asks for what a program
// cannot call (the server checks every call itself).
func TestIsolatedWorkerGoneWrong(t *testing.T) {
	t.Parallel()

	var counts counters

	env := fakeEnv(&counts)

	for args, want := range map[string]string{
		"worker-panics":  "the program crashed: panic: worker broke",
		"worker-garbles": "not the protocol",
	} {
		if _, err := Isolated(context.Background(), env, testLimits, `return 1`, worker(t, args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}

	// One that exits before taking the program still says why: this program outgrows the pipe, so
	// sending it fails once the worker is gone.
	large := "return 1 // " + strings.Repeat("x", 1<<20)
	if _, err := Isolated(context.Background(), env, testLimits, large, worker(t, "worker-garbles")); err == nil || !strings.Contains(err.Error(), "not the protocol") {
		t.Errorf("worker gone before the program: %v", err)
	}

	out, err := Isolated(context.Background(), env, testLimits, `return 1`, worker(t, "worker-rogue"))
	if err != nil || !strings.Contains(string(out), "not available") || counts.calls.Load() != 0 {
		t.Errorf("rogue worker: %s %v, %d calls ran", out, err, counts.calls.Load())
	}

	if _, err := Isolated(context.Background(), env, testLimits, `return 1`, Command("/nonexistent/server", testVersion)); err == nil || !strings.Contains(err.Error(), "could not start") {
		t.Errorf("no worker: %v", err)
	}
}

// Starting a worker costs a few tens of milliseconds a program (the test binary here; go test -v shows it).
func TestIsolatedOverhead(t *testing.T) {
	t.Parallel()

	const runs = 10

	env := fakeEnv(&counters{})

	measure := func(run runner) time.Duration {
		start := time.Now()

		for range runs {
			if _, err := run(context.Background(), env, testLimits, `return rf.echo({a: 1})`); err != nil {
				t.Fatal(err)
			}
		}

		return time.Since(start) / runs
	}

	in, out := measure(Run), measure(inWorker(t))
	t.Logf("a program takes %s in this process, %s in a worker: %s to start one", in, out, out-in)

	if out > 5*time.Second { // only a sanity bound: the race detector and the memory-heavy tests beside it slow it down
		t.Errorf("a program in a worker takes %s", out)
	}
}

// The server answers lookup, help and call, takes done as the result, and refuses anything else.
func TestServe(t *testing.T) {
	t.Parallel()

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	limits := testLimits
	limits.Calls = 1

	for _, test := range []struct {
		name    string
		ctx     context.Context
		in      string
		out     string // the result, or part of the error
		replies string // what the server wrote
	}{
		{name: "result", in: `{"op":"done","text":"{\"a\":1}"}` + "\n", out: `{"a":1}`},
		{name: "error", in: `{"op":"done","failed":true,"text":"boom"}` + "\n", out: "boom"},
		{name: "result not JSON", in: `{"op":"done","text":"{"}` + "\n", out: "it wrote output that is not the protocol: a result that is not JSON"},
		{name: "result too big", in: `{"op":"done","text":"\"` + strings.Repeat("x", 999) + `\""}` + "\n", out: "over the 1 KB limit"},
		{name: "unknown message", in: `{"op":"start"}` + "\n", out: `not the protocol: a message "start"`},
		{name: "not JSON", in: "hello\n", out: "not the protocol"},
		{name: "no result", in: "", out: "it ended without a result (EOF)"},
		{name: "cut short", in: `{"op":"done"`, out: "it ended without a result (unexpected EOF)"},
		{
			name: "lookup and help",
			in:   `{"op":"lookup","id":1,"name":"send"}` + "\n" + `{"op":"lookup","id":2,"name":"echo"}` + "\n" + `{"op":"help","id":3,"name":"echo"}` + "\n" + `{"op":"done","text":"1"}` + "\n",
			out:  "1",
			replies: `{"op":"reply","id":1,"text":"send is not available"}` + "\n" + `{"op":"reply","id":2}` + "\n" +
				`{"op":"reply","id":3,"text":"help for echo"}` + "\n",
		},
		{
			name: "calls within the allowance",
			in:   `{"op":"call","id":1,"name":"send"}` + "\n" + `{"op":"call","id":2,"name":"echo","args":{}}` + "\n" + `{"op":"call","id":3,"name":"echo","args":{}}` + "\n" + `{"op":"done","text":"1"}` + "\n",
			out:  "1",
			replies: `{"op":"reply","id":1,"text":"send is not available","failed":true}` + "\n" + `{"op":"reply","id":3,"text":"the program would make more than 1 calls: split the work across programs","failed":true}` + "\n" +
				`{"op":"reply","id":2,"text":"{}"}` + "\n",
		},
		{
			name:    "a call out of time",
			ctx:     cancelled,
			in:      `{"op":"call","id":1,"name":"echo","args":{}}` + "\n" + `{"op":"done","text":"1"}` + "\n",
			out:     "1",
			replies: `{"op":"reply","id":1,"text":"context canceled","failed":true}` + "\n",
		},
	} {
		var replied strings.Builder

		server := &serverSide{env: fakeEnv(&counters{}), limits: limits, out: &sender{writer: &replied}, slots: make(chan struct{}, 1)}

		ctx := test.ctx
		if ctx == nil {
			ctx = context.Background()
		}

		result, err := server.serve(ctx, newLines(strings.NewReader(test.in), maxLine))
		server.calls.Wait()

		if got := string(result) + errString(err); !strings.Contains(got, test.out) || err != nil && result != nil {
			t.Errorf("%s: %s %v, want %s", test.name, result, err, test.out)
		}

		// Calls answer as they finish, so in any order.
		replies := strings.SplitAfter(replied.String(), "\n")
		slices.Sort(replies)
		want := strings.SplitAfter(test.replies, "\n")
		slices.Sort(want)

		if !slices.Equal(replies, want) {
			t.Errorf("%s: replied\n%s\nwant\n%s", test.name, replied.String(), test.replies)
		}
	}
}

// A crash says what the worker said last, and which calls did run.
func TestCrashed(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		stderr string
		calls  int
		want   string
	}{
		{"", 0, "the program crashed: signal: killed. Nothing it returned was kept."},
		{"goroutine 1\nfatal error: stack overflow\n\nstack...\n", 1, "the program crashed: fatal error: stack overflow. The call it made before that did run. Nothing"},
		{"panic: worker broke!\n\ngoroutine 1 [running]:", 2, "the program crashed: panic: worker broke. The 2 calls it made before that did run. Nothing"},
		{"some words\nthe last line.\n", 0, "the program crashed: the last line. Nothing"},
	} {
		if got := crashed(errors.New("signal: killed"), test.stderr, test.calls); !strings.HasPrefix(got, test.want) || !strings.HasSuffix(got, "run it again") {
			t.Errorf("crashed(%q, %d) = %q, want %q...", test.stderr, test.calls, got, test.want)
		}
	}
}

// The worker's stderr keeps its first and last stderrKeep bytes and drops the middle.
func TestStderrLog(t *testing.T) {
	t.Parallel()

	var log stderrLog

	head, middle, tail := strings.Repeat("h", stderrKeep-1), strings.Repeat("m", 3*stderrKeep), strings.Repeat("t", stderrKeep)

	for _, text := range []string{head, "H" + middle, tail} {
		if written, err := log.Write([]byte(text)); written != len(text) || err != nil {
			t.Fatalf("Write = %d, %v", written, err)
		}
	}

	if got := log.String(); got != head+"H"+tail {
		t.Errorf("kept %d bytes: %.20s...%.20s", len(got), got, got[len(got)-20:])
	}
}
