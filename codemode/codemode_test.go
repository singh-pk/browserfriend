package codemode

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A program gives its result as JSON, or an error saying what went wrong and on which line.
func TestRun(t *testing.T) {
	t.Parallel()
	checkPrograms(t, run)
}

// A program that runs on is stopped at its time limit, or at once when its caller gives up.
func TestRunTimesOut(t *testing.T) {
	t.Parallel()

	env := fakeEnv(&counters{})
	limits := testLimits
	limits.Time = 200 * time.Millisecond

	start := time.Now()
	if _, err := run(context.Background(), env, limits, `while (true) {}`); err == nil || !strings.Contains(err.Error(), "ran out of time (200ms)") || time.Since(start) > 3*time.Second {
		t.Errorf("loop: %v after %s", err, time.Since(start))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := run(ctx, env, testLimits, `while (true) {}`); err == nil || err.Error() != "the program was cancelled" {
		t.Errorf("cancelled: %v", err)
	}
}

// Recursion without end is a RangeError, not a Go stack overflow.
func TestRunRecursion(t *testing.T) {
	t.Parallel()

	if _, err := runCode(t, "function f(n) { return f(n + 1) }; f(0)"); err == nil || !strings.Contains(err.Error(), "RangeError: calls nest more than 5000 deep") {
		t.Errorf("recursion: %v", err)
	}
}

// Programs call the functions on the global the server names, and usage hints name it too.
func TestGlobalName(t *testing.T) {
	t.Parallel()

	env := fakeEnv(&counters{})
	env.Global = "ex"

	for _, test := range []struct {
		env       Env
		code, out string
		err       string
	}{
		{env: env, code: `return ex.echo({a: 1})`, out: `{"a":1}`},
		{env: env, code: `return rf.echo({})`, err: "rf is not defined"},
		{env: env, code: `ex.help()`, err: `ex.help("echo")`},
		{env: env, code: `ex.batch(1)`, err: `ex.batch([["echo", {...}], ["fail", {...}]])`},
		{env: env, code: `ex.echo(1)`, err: `such as ex.echo({...})`},
	} {
		out, err := run(context.Background(), test.env, testLimits, test.code)
		if test.err == "" && (err != nil || string(out) != test.out) || test.err != "" && !strings.Contains(errString(err), test.err) {
			t.Errorf("%s: %s, %v; want %s%s", test.code, out, err, test.out, test.err)
		}
	}
}

// badGlobals are not identifiers, are reserved words, or are names the runtime defines.
var badGlobals = []string{"", "a.b", "1x", "rf ", "undefined", "NaN", "Error", "globalThis", "this", "arguments", "eval", "await", "yield", "let"}

// The limits travel to the worker under fixed names.
func TestLimitsWireNames(t *testing.T) {
	t.Parallel()

	encoded, _ := json.Marshal(Limits{Time: time.Second, Calls: 2, Result: 3, Parallel: 4})
	if string(encoded) != `{"time_ns":1000000000,"calls":2,"result":3,"parallel":4}` {
		t.Errorf("%s", encoded)
	}
}

// wireBytes counts what encoding/json adds to JSON text as it writes it, and nothing else.
func TestWireBytes(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]int{
		``:                 0,
		`{"a":"b"}`:        9,
		`"<>&"`:            2 + 3*6,
		"\"\u2028\u2029\"": 2 + 2*6,
		`"中é"`:             2 + 3 + 2,
		`"\u0001"`:         8, // already escaped by JSON.stringify
	} {
		if got := wireBytes(text); got != want {
			t.Errorf("wireBytes(%s) = %d, want %d", text, got, want)
		}

		if encoded, _ := json.Marshal(json.RawMessage(text)); text != "" && len(encoded) != wireBytes(text) {
			t.Errorf("%s: encoding/json writes %d bytes, wireBytes says %d", text, len(encoded), wireBytes(text))
		}
	}
}

// A saved program is a function on the global: it takes its arguments as args, calls the functions,
// and counts against the program's limits. One that does not compile fails only when it is called.
func TestSavedPrograms(t *testing.T) {
	t.Parallel()

	for name, run := range map[string]runner{"run": run, "worker": inWorker(t)} {
		env := fakeEnv(&counters{})
		env.Programs = map[string]string{"twice": `return [await rf.echo(args), await rf.echo(args)]`, "broken": `return (`, "echo": `return "not this"`}

		for _, test := range []struct{ code, out, err string }{
			{code: `return rf.twice({ n: 1 })`, out: `[{"n":1},{"n":1}]`},
			{code: `return [typeof rf.twice, "twice" in rf, Object.keys(rf).includes("twice")]`, out: `["function",true,true]`},
			{code: `return rf.echo({ a: 1 })`, out: `{"a":1}`},
			{code: `return rf.broken({})`, err: "the saved program broken does not compile"},
			{code: `try { await rf.broken({}) } catch (e) {} return rf.twice({})`, out: `[{},{}]`},
		} {
			out, err := run(context.Background(), env, testLimits, test.code)
			if test.err != "" {
				if err == nil || !strings.Contains(err.Error(), test.err) {
					t.Errorf("%s: %s: got %s, %v", name, test.code, out, err)
				}

				continue
			}

			if err != nil || string(out) != test.out {
				t.Errorf("%s: %s: got %s, %v; want %s", name, test.code, out, err, test.out)
			}
		}
	}
}
