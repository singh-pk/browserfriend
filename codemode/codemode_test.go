package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeEnv has two functions: echo returns its arguments, fail fails; send is an action.
func fakeEnv(calls *atomic.Int32, running *atomic.Int32, peak *atomic.Int32) Env {
	return Env{
		Global: "rf",
		Names:  []string{"echo", "fail", "slow", "text"},
		Lookup: func(name string) error {
			switch name {
			case "echo", "fail", "slow", "text":
				return nil
			case "send":
				return errors.New("send takes an action: call it with the action tool")
			}
			return errors.New("no function " + name)
		},
		Help: func(name string) (string, error) { return "help for " + name, nil },
		Call: func(ctx context.Context, name string, args json.RawMessage) (string, error) {
			calls.Add(1)
			switch name {
			case "fail":
				return "", errors.New("it failed: bad id")
			case "text":
				return "plain words", nil
			case "slow":
				n := running.Add(1)
				for {
					p := peak.Load()
					if n <= p || peak.CompareAndSwap(p, n) {
						break
					}
				}
				select {
				case <-time.After(30 * time.Millisecond):
				case <-ctx.Done():
				}
				running.Add(-1)
			}
			return string(args), nil
		},
	}
}

var lim = Limits{Time: 5 * time.Second, Calls: 10, Result: 1000, Parallel: 4}

func runCode(t *testing.T, code string) (string, error) {
	t.Helper()
	var calls, running, peak atomic.Int32
	out, err := Run(context.Background(), fakeEnv(&calls, &running, &peak), lim, code)
	return string(out), err
}

func TestRunReturnsJSON(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{
		`return rf.echo({a: 1, b: [1, 2]})`: `{"a":1,"b":[1,2]}`,
		`const r = rf.echo({rows: [{id: "x", n: 2}, {id: "y", n: 5}]}); return r.rows.filter(x => x.n > 3).map(x => x.id)`: `["y"]`,
		`return await rf.echo({})`: `{}`,
		`rf.echo()`:                `null`,
		`return rf.text()`:         `"plain words"`,
		`try { rf.fail({}) } catch (e) { return e.message }`: `"it failed: bad id"`,
		`return rf.help("send")`:                             `"help for send"`,
		`return Object.keys(rf).length`:                      `6`,
	} {
		out, err := runCode(t, code)
		if err != nil || out != want {
			t.Errorf("%s: %s, %v; want %s", code, out, err, want)
		}
	}
}

func TestRunErrors(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{
		"return rf.send({})":                       "send takes an action: call it with the action tool (line 1)",
		"const a = 1;\nreturn rf.fail({id: 2})":    "it failed: bad id (line 2)",
		"return rf.nope()":                         "no function nope",
		"return rf.echo(5)":                        "echo takes one object of arguments",
		"return {":                                 "SyntaxError",
		"\n\nreturn x.y":                           "ReferenceError: x is not defined (line 3)",
		"return 'x'.repeat(2000)":                  "over the 1 KB limit",
		"for (let i = 0; i < 11; i++) rf.echo({})": "more than 10 calls",
		"return require('fs')":                     "require is not defined",
		"setTimeout(() => 1, 1)":                   "setTimeout is not defined",
	} {
		_, err := runCode(t, code)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", code, err, want)
		}
	}
}

func TestBatch(t *testing.T) {
	t.Parallel()
	var calls, running, peak atomic.Int32
	l := lim
	l.Calls = 100
	out, err := Run(context.Background(), fakeEnv(&calls, &running, &peak), l,
		`return rf.batch([["echo", {i: 0}], ["fail", {}], ["send", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow", {}], ["slow", {}]])`)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(out, &got); err != nil || len(got) != 9 {
		t.Fatalf("%s %v", out, err)
	}
	if got[0]["ok"].(map[string]any)["i"] != 0.0 || got[1]["error"] != "it failed: bad id" || !strings.Contains(got[2]["error"].(string), "action tool") {
		t.Errorf("batch: %s", out)
	}
	if calls.Load() != 8 || peak.Load() > 4 || peak.Load() < 2 {
		t.Errorf("calls %d, peak %d running at once (want 8, at most 4)", calls.Load(), peak.Load())
	}
}

func TestRunTimesOut(t *testing.T) {
	t.Parallel()
	var calls, running, peak atomic.Int32
	l := lim
	l.Time = 200 * time.Millisecond
	start := time.Now()
	_, err := Run(context.Background(), fakeEnv(&calls, &running, &peak), l, `while (true) {}`)
	if err == nil || !strings.Contains(err.Error(), "ran out of time") || time.Since(start) > 3*time.Second {
		t.Errorf("loop: %v after %s", err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, fakeEnv(&calls, &running, &peak), lim, `while (true) {}`); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Errorf("cancelled: %v", err)
	}
}

// The returned value is written exactly as JSON.stringify writes it, up to the byte limit and the depth
// limit and no further.
func TestResultJSONAndLimits(t *testing.T) {
	t.Parallel()
	var calls, running, peak atomic.Int32
	l := lim
	l.Result = 1 << 20
	for code, want := range map[string]string{
		`return {d: new Date(0), u: undefined, f() {}, n: null, s: Symbol("x"), arr: [undefined, () => 1, NaN, "é\n"], m: new Map([[1, 2]]), nested: {a: {b: [1, "x", true, false]}}, t: {toJSON() { return "T" }}}`: `{"d":"1970-01-01T00:00:00.000Z","n":null,"arr":[null,null,null,"é\n"],"m":{},"nested":{"a":{"b":[1,"x",true,false]}},"t":"T"}`,
		`let a = []; for (let i = 1; i < 1000; i++) a = [a]; return JSON.stringify(a).length`:                                                                                                                        `2000`,
		`let a = []; for (let i = 1; i < 1000; i++) a = [a]; return a.length`:                                                                                                                                        `1`,
	} {
		out, err := Run(context.Background(), fakeEnv(&calls, &running, &peak), l, code)
		if err != nil || string(out) != want {
			t.Errorf("%s: %s %v, want %s", code, out, err, want)
		}
	}
	nest := func(n int) string {
		return fmt.Sprintf("let a = []; for (let i = 1; i < %d; i++) a = [a]; return a", n)
	}
	if out, err := Run(context.Background(), fakeEnv(&calls, &running, &peak), l, nest(maxDepth)); err != nil || len(out) != 2*maxDepth {
		t.Errorf("%d deep: %d bytes, %v", maxDepth, len(out), err)
	}
	if _, err := Run(context.Background(), fakeEnv(&calls, &running, &peak), l, nest(maxDepth+1)); err == nil || !strings.Contains(err.Error(), "nest more than 1000 deep") {
		t.Errorf("%d deep: %v", maxDepth+1, err)
	}
	// The limit is on the exact bytes: a string of 998 characters is 1000 with its quotes.
	if out, err := runCode(t, `return "x".repeat(998)`); err != nil || len(out) != 1000 {
		t.Errorf("at the limit: %d bytes, %v", len(out), err)
	}
	if _, err := runCode(t, `return "x".repeat(999)`); err == nil || !strings.Contains(err.Error(), "over the 1 KB limit") {
		t.Errorf("past the limit: %v", err)
	}
	if _, err := runCode(t, `return ["x".repeat(500), "y".repeat(500)]`); err == nil || !strings.Contains(err.Error(), "over the 1 KB limit") {
		t.Errorf("past the limit in parts: %v", err)
	}
}

// Programs call the functions on the global the engine names; a missing or malformed name is refused
// before anything runs.
func TestGlobalName(t *testing.T) {
	t.Parallel()
	var calls, running, peak atomic.Int32
	env := fakeEnv(&calls, &running, &peak)
	env.Global = "ex"
	if out, err := Run(context.Background(), env, lim, `return ex.echo({a: 1})`); err != nil || string(out) != `{"a":1}` {
		t.Errorf("ex global: %s %v", out, err)
	}
	if _, err := Run(context.Background(), env, lim, `return rf.echo({})`); err == nil || !strings.Contains(err.Error(), "rf is not defined") {
		t.Errorf("another product's global: %v", err)
	}
	if _, err := Run(context.Background(), env, lim, `ex.help()`); err == nil || !strings.Contains(err.Error(), `ex.help("echo")`) {
		t.Errorf("help message names the global and a function: %v", err)
	}
	if _, err := Run(context.Background(), env, lim, `ex.batch(1)`); err == nil || !strings.Contains(err.Error(), `ex.batch([["echo", {...}], ["fail", {...}]])`) {
		t.Errorf("batch message names the global and functions: %v", err)
	}
	one := env
	one.Names = []string{"echo"}
	if _, err := Run(context.Background(), one, lim, `ex.batch(1)`); err == nil || !strings.Contains(err.Error(), `["echo", {...}], ["name", {...}]`) {
		t.Errorf("batch message with one function: %v", err)
	}
	w := worker(t, WorkerCommand)
	if out, err := Isolated(context.Background(), env, lim, `return [Object.keys(ex).length > 0, typeof rf]`, w); err != nil || string(out) != `[true,"undefined"]` {
		t.Errorf("a worker uses the global it is given: %s %v", out, err)
	}
	for _, bad := range []string{"", "a.b", "1x", "rf ", "undefined", "NaN", "Error", "globalThis", "this", "arguments", "eval", "await", "yield", "let"} {
		env.Global = bad
		if _, err := Run(context.Background(), env, lim, `return 1`); err == nil || calls.Load() != 1 {
			t.Errorf("global %q accepted", bad)
		}
		if _, err := Isolated(context.Background(), env, lim, `return 1`, w); err == nil || !strings.Contains(err.Error(), "not a free JavaScript name") {
			t.Errorf("global %q accepted by a worker: %v", bad, err)
		}
	}
}
