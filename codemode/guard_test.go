package codemode

import (
	"strings"
	"testing"
	"time"
)

// What would crash or hang the server ends the worker instead: memory past maxMemory (the watcher, or
// on Linux the address-space cap of limitOS), and a stack overflow in a built-in past maxStack. Each
// is an Error saying why, and the next program runs as usual.
func TestGuardEndsTheWorker(t *testing.T) {
	t.Parallel()

	limits := testLimits
	limits.Time = time.Minute

	// Five million arrays nested in each other take more memory than a worker may hold; two hundred
	// thousand do not, but are too deep for String to walk.
	const huge, deep = "let a = []; for (let i = 0; i < 5e6; i++) a = [a]; ", "let a = []; for (let i = 0; i < 2e5; i++) a = [a]; "
	for code, want := range map[string]string{
		huge + "return a.flat(Infinity).length": "the program crashed: fatal error: the program used more than 512 MB of memory",
		huge + "return a":                       "the program crashed: fatal error: the program used more than 512 MB of memory",
		deep + "return String(a)":               "the program crashed: fatal error: stack overflow",
		`return "x".repeat(1 << 30).length`:     "the program crashed", // over the memory limit, or the race detector's allocator gives up first
	} {
		start := time.Now()

		_, err := isolated(t, limits, code)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}

		t.Logf("%s: %v in %s", code, err, time.Since(start).Round(time.Millisecond))

		if out, err := isolated(t, limits, "return rf.echo({ok: true})"); err != nil || out != `{"ok":true}` {
			t.Errorf("after %s: %s %v", code, out, err)
		}
	}
}
