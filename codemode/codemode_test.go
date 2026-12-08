package codemode

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A program gives its result as JSON, or an Error saying what went wrong and on which line.
func TestRun(t *testing.T) {
	t.Parallel()
	checkPrograms(t, Run)
}

// batch runs its calls at most Parallel at a time and gives each one's result or error, in order.
func TestBatch(t *testing.T) {
	t.Parallel()
	checkBatch(t, Run)
}

// Once the time is up, none of the calls still waiting their turn in a batch runs.
func TestBatchNoCallsAfterTheTimeLimit(t *testing.T) {
	t.Parallel()
	checkNoLateCalls(t, Run)
}

// A program that runs on is stopped at its time limit, or at once when its caller gives up.
func TestRunTimesOut(t *testing.T) {
	t.Parallel()

	env := fakeEnv(&counters{})
	limits := testLimits
	limits.Time = 200 * time.Millisecond

	start := time.Now()
	if _, err := Run(context.Background(), env, limits, `while (true) {}`); err == nil || !strings.Contains(err.Error(), "ran out of time (200ms)") || time.Since(start) > 3*time.Second {
		t.Errorf("loop: %v after %s", err, time.Since(start))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := Run(ctx, env, testLimits, `while (true) {}`); err == nil || err.Error() != "the program was cancelled" {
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
	one := env
	one.Names = []string{"echo"}

	for _, test := range []struct {
		env       Env
		code, out string
		err       string
	}{
		{env: env, code: `return ex.echo({a: 1})`, out: `{"a":1}`},
		{env: env, code: `return rf.echo({})`, err: "rf is not defined"},
		{env: env, code: `ex.help()`, err: `ex.help("echo")`},
		{env: env, code: `ex.batch(1)`, err: `ex.batch([["echo", {...}], ["fail", {...}]])`},
		{env: one, code: `ex.batch(1)`, err: `ex.batch([["echo", {...}], ["name", {...}]])`},
		{env: env, code: `ex.echo(1)`, err: `such as ex.echo({...})`},
	} {
		out, err := Run(context.Background(), test.env, testLimits, test.code)
		if test.err == "" && (err != nil || string(out) != test.out) || test.err != "" && !strings.Contains(errString(err), test.err) {
			t.Errorf("%s: %s, %v; want %s%s", test.code, out, err, test.out, test.err)
		}
	}
}

// A global the program could not use is refused before anything runs.
func TestBadGlobalRefused(t *testing.T) {
	t.Parallel()

	for _, bad := range badGlobals {
		var counts counters

		env := fakeEnv(&counts)

		env.Global = bad
		if _, err := Run(context.Background(), env, testLimits, `return rf.echo({})`); err == nil || !strings.Contains(err.Error(), "not a free JavaScript name") || counts.calls.Load() != 0 {
			t.Errorf("global %q: %v", bad, err)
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
