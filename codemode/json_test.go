package codemode

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The returned value is written exactly as JSON.stringify writes it, up to the depth limit and no
// further.
func TestResultJSON(t *testing.T) {
	t.Parallel()

	env := fakeEnv(&counters{})
	limits := testLimits
	limits.Result = 1 << 20

	nest := func(depth int) string {
		return fmt.Sprintf("let a = []; for (let i = 1; i < %d; i++) a = [a]; return a", depth)
	}

	for code, want := range map[string]string{
		`return {d: new Date(0), u: undefined, f() {}, n: null, s: Symbol("x"), arr: [undefined, () => 1, NaN, "é\n"], m: new Map([[1, 2]]), nested: {a: {b: [1, "x", true, false]}}, t: {toJSON() { return "T" }}}`: `{"d":"1970-01-01T00:00:00.000Z","n":null,"arr":[null,null,null,"é\n"],"m":{},"nested":{"a":{"b":[1,"x",true,false]}},"t":"T"}`,
		`let a = []; for (let i = 1; i < 1000; i++) a = [a]; return JSON.stringify(a).length`:                                                                                                                        `2000`,
		`let a = []; for (let i = 1; i < 1000; i++) a = [a]; return a.length`:                                                                                                                                        `1`,
		nest(maxDepth): strings.Repeat("[", maxDepth) + strings.Repeat("]", maxDepth),
	} {
		out, err := run(context.Background(), env, limits, code)
		if err != nil || string(out) != want {
			t.Errorf("%.80s: %.80s %v, want %.80s", code, out, err, want)
		}
	}

	for code, want := range map[string]string{
		nest(maxDepth + 1):                            "the returned value cannot be turned into JSON: objects or arrays nest more than 1000 deep",
		"const a = []; a[0] = a; return a":            "the returned value cannot be turned into JSON",
		"return {toJSON() { throw new Error('no') }}": "the returned value cannot be turned into JSON",
	} {
		if _, err := run(context.Background(), env, limits, code); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.80s: %v, want %q", code, err, want)
		}
	}
}

// The result limit is on the exact bytes: a value whose JSON is just the limit is returned, one byte
// more is refused, whatever the value holds.
func TestResultLimitExact(t *testing.T) {
	t.Parallel()

	env := fakeEnv(&counters{})

	for _, value := range []string{
		`"x".repeat(998)`,
		`["x".repeat(500), "y".repeat(490)]`,
		`{a: 1, bb: "é", c: null, d: true, e: false, f: [1.5, -2], g: {}}`,
		`{skip: undefined, f() {}, s: Symbol("x"), kept: 1}`,
		`[undefined, () => 1, Symbol("x"), null]`,
		`new Array(150).fill(false)`,
		`[{toJSON() { return "longer than it looks" }}]`,
	} {
		code := "return " + value

		full, err := runCode(t, code)
		if err != nil {
			t.Fatalf("%s: %v", value, err)
		}

		limits := testLimits

		limits.Result = len(full)
		if out, err := run(context.Background(), env, limits, code); err != nil || string(out) != full {
			t.Errorf("%s at its own size (%d): %s, %v", value, len(full), out, err)
		}

		limits.Result-- // the worker counts the fewest bytes; the server checks the exact size
		if _, err := Isolated(context.Background(), env, limits, code, worker(t, WorkerCommand)); err == nil || !strings.Contains(err.Error(), "KB limit") {
			t.Errorf("%s one byte over (%d): %v", value, limits.Result, err)
		}
	}
}

// A value too big is refused as soon as it passes the limit, without writing the rest.
func TestResultTooBigStopsEarly(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.Time = time.Minute
	start := time.Now()

	_, err := run(context.Background(), fakeEnv(&counters{}), limits, `return new Array(5e6).fill("x")`)
	if err == nil || !strings.Contains(err.Error(), "over the 1 KB limit") {
		t.Errorf("huge result: %v", err)
	}

	t.Logf("refused in %s", time.Since(start))
}

// Writing the result stops at the time limit too.
func TestResultStopsAtTheTimeLimit(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.Time = 200 * time.Millisecond

	_, err := run(context.Background(), fakeEnv(&counters{}), limits, `return {toJSON() { while (true) {} }}`)
	if err == nil || !strings.Contains(err.Error(), "ran out of time (200ms)") {
		t.Errorf("stuck toJSON: %v", err)
	}
}

// Arguments go to a function as their JSON, within the same depth limit.
func TestArgsJSON(t *testing.T) {
	t.Parallel()

	for code, want := range map[string]string{
		`return rf.echo({a: undefined, b: [undefined], d: new Date(0)})`: `{"b":[null],"d":"1970-01-01T00:00:00.000Z"}`,
		`return rf.echo({t: {toJSON() { return 1 }}})`:                   `{"t":1}`,
	} {
		if out, err := runCode(t, code); err != nil || out != want {
			t.Errorf("%s: %s %v, want %s", code, out, err, want)
		}
	}

	_, err := runCode(t, "let a = []; for (let i = 0; i < 2e3; i++) a = [a]; return rf.echo({a})")
	if err == nil || !strings.Contains(err.Error(), "echo: arguments cannot be turned into JSON: objects or arrays nest more than 1000 deep") {
		t.Errorf("deep arguments: %v", err)
	}
}
