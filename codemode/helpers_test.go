package codemode

import (
	"context"
	"encoding/json"
	"errors"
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
			reader := newLines(os.Stdin, 0)
			reader.next()

			out := &sender{writer: os.Stdout}
			out.send(message{Operation: operationCall, ID: 1, Name: "send", Args: json.RawMessage(`{}`)})

			reply, _ := reader.next()
			encoded, _ := json.Marshal(reply.Text)
			out.send(message{Operation: operationDone, Text: string(encoded)})
			os.Exit(0)
		}
	}

	os.Exit(m.Run())
}

// testVersion is the server version this test binary's worker serves.
const testVersion = "0.0.0-test"

// worker is a Worker that runs this test binary with args.
func worker(t testing.TB, args ...string) Worker {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return Worker{Start: func() *exec.Cmd { return exec.Command(executable, args...) }, Version: testVersion}
}

// counters are what fakeEnv's calls record: how many ran, and how many slow ones ran at once.
type counters struct {
	calls, running, peak atomic.Int32
}

// fakeEnv has four functions: echo returns its arguments, fail fails, slow takes 30ms, text returns
// plain words. send is an action no program may call.
func fakeEnv(counts *counters) Env {
	return Env{
		Global: "rf",
		Names:  []string{"echo", "fail", "slow", "text"},
		Lookup: func(name string) error {
			switch name {
			case "echo", "fail", "slow", "text":
				return nil
			case "send":
				return errors.New("send is not available")
			}

			return errors.New("no function " + name)
		},
		Help: func(name string) (string, error) { return "help for " + name, nil },
		Call: func(ctx context.Context, name string, args json.RawMessage) (string, error) {
			counts.calls.Add(1)

			switch name {
			case "fail":
				return "", errors.New("it failed: bad id")
			case "text":
				return "plain words", nil
			case "slow":
				running := counts.running.Add(1)
				for {
					peak := counts.peak.Load()
					if running <= peak || counts.peak.CompareAndSwap(peak, running) {
						break
					}
				}

				select {
				case <-time.After(30 * time.Millisecond):
				case <-ctx.Done():
				}

				counts.running.Add(-1)
			}

			return string(args), nil
		},
	}
}

var testLimits = Limits{Time: 5 * time.Second, Calls: 10, Result: 1000, Parallel: 4}

// runner runs a program: Run in this process, or Isolated in a worker.
type runner func(ctx context.Context, env Env, limits Limits, code string) (json.RawMessage, error)

func inWorker(t testing.TB) runner {
	testWorker := worker(t, WorkerCommand)

	return func(ctx context.Context, env Env, limits Limits, code string) (json.RawMessage, error) {
		return Isolated(ctx, env, limits, code, testWorker)
	}
}

// runCode runs code in this process on a fresh fakeEnv under testLimits.
func runCode(t *testing.T, code string) (string, error) {
	t.Helper()

	out, err := Run(context.Background(), fakeEnv(&counters{}), testLimits, code)

	return string(out), err
}

// isolated runs code in a worker on a fresh fakeEnv under limits.
func isolated(t *testing.T, limits Limits, code string) (string, error) {
	t.Helper()
	out, err := Isolated(context.Background(), fakeEnv(&counters{}), limits, code, worker(t, WorkerCommand))

	return string(out), err
}

func errString(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

// programs are code and what it gives under testLimits on fakeEnv: its JSON, or a part of its error. Run and
// Isolated give the same for each.
var programs = []struct{ code, out, err string }{
	{code: `return rf.echo({a: 1, b: [1, 2]})`, out: `{"a":1,"b":[1,2]}`},
	{code: `const r = rf.echo({rows: [{id: "x", n: 2}, {id: "y", n: 5}]}); return r.rows.filter(x => x.n > 3).map(x => x.id)`, out: `["y"]`},
	{code: `return await rf.echo({})`, out: `{}`},
	{code: `rf.echo()`, out: `null`},
	{code: `return rf.echo(null)`, out: `{}`},
	{code: `return () => 1`, out: `null`},
	{code: `return rf.text()`, out: `"plain words"`},
	{code: `return {s: "<b> & \u2028 é", n: [1.5, -0, 1e21]}`, out: "{\"s\":\"<b> & \u2028 é\",\"n\":[1.5,0,1e+21]}"},
	{code: `try { rf.fail({}) } catch (e) { return e.message }`, out: `"it failed: bad id"`},
	{code: `return rf.help("send")`, out: `"help for send"`},
	{code: `return rf.help("rf.echo")`, out: `"help for echo"`},
	{code: `return Object.keys(rf)`, out: `["echo","fail","slow","text","batch","help"]`},
	{code: `return ["send" in rf, "echo" in rf, "batch" in rf]`, out: `[false,true,true]`},
	{code: `rf.echo = 1; delete rf.echo; return typeof rf.echo`, out: `"function"`},
	{code: "return rf.send({})", err: "send is not available (line 1)"},
	{code: "const a = 1;\nreturn rf.fail({id: 2})", err: "it failed: bad id (line 2)"},
	{code: "return rf.nope()", err: "no function nope"},
	{code: "return rf.echo(5)", err: "echo takes one object of arguments, such as rf.echo({...})"},
	{code: "return rf.echo([1])", err: "echo takes one object of arguments"},
	{code: "return rf.echo(() => 1)", err: "echo takes one object of arguments"},
	{code: "return {", err: "SyntaxError"},
	{code: "\n\nreturn x.y", err: "ReferenceError: x is not defined (line 3)"},
	{code: "throw 'plain'", err: "the program threw plain"},
	{code: "throw {name: 'Custom', message: 'went wrong'}", err: "Custom: went wrong"},
	{code: "throw {}", err: "[object Object]"},
	{code: "await new Promise(() => {})", err: "the program did not finish (nothing here waits: there are no timers)"},
	{code: "return 'x'.repeat(2000)", err: "over the 1 KB limit"},
	{code: "for (let i = 0; i < 11; i++) rf.echo({})", err: "more than 10 calls"},
	{code: "return rf.batch(new Array(11).fill(['echo', {}]))", err: "more than 10 calls"},
	{code: "return rf.batch([1])", err: "rf.batch item 0 is not a [name, args] pair"},
	{code: "return rf.batch([[]])", err: "rf.batch item 0 has no function name"},
	{code: "return rf.help()", err: `rf.help takes a function name: rf.help("echo")`},
	{code: "return require('fs')", err: "require is not defined"},
	{code: "setTimeout(() => 1, 1)", err: "setTimeout is not defined"},
}

// checkPrograms runs every one of programs and checks what it gives.
func checkPrograms(t *testing.T, run runner) {
	t.Helper()

	for _, program := range programs {
		out, err := run(context.Background(), fakeEnv(&counters{}), testLimits, program.code)
		if program.err == "" && (err != nil || string(out) != program.out) || program.err != "" && !strings.Contains(errString(err), program.err) {
			t.Errorf("%q: %s, %v; want %s%s", program.code, out, err, program.out, program.err)
		}
	}
}

// checkBatch runs a batch of a call that works, one that fails, one that is refused and six slow
// ones, and checks the results in order and that at most testLimits.Parallel calls ran at once.
func checkBatch(t *testing.T, run runner) {
	t.Helper()

	var counts counters

	limits := testLimits
	limits.Calls = 100

	out, err := run(context.Background(), fakeEnv(&counts), limits,
		`return rf.batch([["echo", {i: 0}], ["fail", {}], ["send", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow"]])`)
	if err != nil {
		t.Fatal(err)
	}

	var got []map[string]any
	if err := json.Unmarshal(out, &got); err != nil || len(got) != 9 {
		t.Fatalf("%s %v", out, err)
	}

	if got[0]["ok"].(map[string]any)["i"] != 0.0 || got[1]["error"] != "it failed: bad id" || !strings.Contains(got[2]["error"].(string), "not available") {
		t.Errorf("batch: %s", out)
	}

	if counts.calls.Load() != 8 || counts.peak.Load() > 4 || counts.peak.Load() < 2 {
		t.Errorf("calls %d, peak %d running at once (want 8, at most 4)", counts.calls.Load(), counts.peak.Load())
	}
}

// checkNoLateCalls runs a batch of 50 slow calls one at a time under a 300ms limit: none may start
// after the limit.
func checkNoLateCalls(t *testing.T, run runner) {
	t.Helper()

	var (
		counts counters
		late   atomic.Int32
	)

	env := fakeEnv(&counts)

	inner := env.Call
	env.Call = func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		if ctx.Err() != nil {
			late.Add(1)
		}

		return inner(ctx, name, args)
	}

	limits := Limits{Time: 300 * time.Millisecond, Calls: 100, Result: 1000, Parallel: 1}
	// The batch may still return, its late calls as errors, before the program is stopped.
	run(context.Background(), env, limits, `const r = []; for (let i = 0; i < 50; i++) r.push(["slow", {}]); return rf.batch(r).length`)

	if late.Load() != 0 || counts.calls.Load() >= 50 {
		t.Errorf("%d of %d calls ran after the time limit", late.Load(), counts.calls.Load())
	}
}
