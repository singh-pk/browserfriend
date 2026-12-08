package mcptool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

// A failing Func says why in the right words, in a program or called directly, and a panicking
// handler fails only its own call.
func TestFailures(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)

	for how, want := range map[string]string{"said": "said plainly", "plain": "Error: plain", "panic": "Error: boom"} {
		out, isErr := fixture.program(t, `return ex.fails({how: "`+how+`"})`)
		if !isErr || !strings.Contains(out, want) || how == "said" && strings.Contains(out, "Error: ") {
			t.Errorf("%s: %s", how, out)
		}

		direct := fixture.tool.call(t.Context(), "fails", json.RawMessage(`{"how":"`+how+`"}`))
		if !direct.IsError || Text(direct) != want {
			t.Errorf("%s called directly: %s", how, Text(direct))
		}
	}

	if out, _ := fixture.program(t, `return ex.status()`); !strings.Contains(out, `"ok":true`) {
		t.Errorf("after the panics: %s", out)
	}
}

// Arguments the schema allows but In cannot hold fail the call, naming the function.
func TestUndecodableArguments(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	if result := fixture.tool.functions["note"].run(t.Context(), json.RawMessage(`{"text": 3}`)); !result.IsError || !strings.HasPrefix(Text(result), "arguments for note: ") {
		t.Errorf("undecodable: %s", Text(result))
	}

	if result := fixture.tool.functions["note"].run(t.Context(), nil); result.IsError || Text(result) != "" {
		t.Errorf("no arguments: %s", Text(result))
	}
}

// Finished background work comes after a result, once.
func TestEvents(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.mutex.Lock()
	fixture.events = []any{map[string]any{"event": "done"}}
	fixture.mutex.Unlock()

	if out, _ := fixture.program(t, `return 1`); out != "1\n"+`{"events":[{"event":"done"}]}` {
		t.Errorf("with events: %q", out)
	}

	if out, _ := fixture.program(t, `return ex.page_click({ref: "e1"})`); out != "clicked e1" {
		t.Errorf("events announced twice: %q", out)
	}
}

// Misconfiguration is a programming error, found at once.
func TestMisuse(t *testing.T) {
	t.Parallel()
	good := Config{Global: "ex", Example: "return ex.a()", Limits: codemode.Limits{Time: time.Second, Calls: 1, Result: 1, Parallel: 1}, Worker: testWorker}
	for name, mess := range map[string]func(*Config){
		"without a worker":         func(config *Config) { config.Worker = codemode.Worker{} },
		"with a global not a name": func(config *Config) { config.Global = "Ex" },
		"without an example":       func(config *Config) { config.Example = "" },
		"with no time":             func(config *Config) { config.Limits.Time = 0 },
		"with no calls":            func(config *Config) { config.Limits.Calls = 0 },
		"with no result":           func(config *Config) { config.Limits.Result = 0 },
		"with no parallel calls":   func(config *Config) { config.Limits.Parallel = 0 },
	} {
		config := good
		mess(&config)
		panics(t, "New "+name, func() { New(config) })
	}

	tool := New(good)
	none := func(context.Context, struct{}) (any, error) { return nil, nil }
	for _, bad := range []string{"", "ex.a", "A", "1a", "a-b", "_a"} {
		panics(t, "Add "+bad, func() { Add(tool, Func{Name: bad, Schema: Object{"type": "object"}}, none) })
	}

	Add(tool, Func{Name: "a_1", Schema: Object{"type": "object"}}, none)
	panics(t, "Add twice", func() { Add(tool, Func{Name: "a_1", Schema: Object{"type": "object"}}, none) })

	if result := tool.withEvents(tool.call(t.Context(), "a_1", nil)); result.IsError || len(result.Content) != 1 || Text(result) != "null" {
		t.Errorf("no events, nil result: %+v", result.Content)
	}
}

func panics(t *testing.T, name string, function func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s did not panic", name)
		}
	}()
	function()
}

func TestText(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		result *mcp.CallToolResult
		want   string
	}{
		{nil, ""},
		{&mcp.CallToolResult{}, ""},
		{&mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{}}}, ""},
		{ok("hi"), "hi"},
		{ok(map[string]int{"a": 1}), `{"a":1}`},
	} {
		if got := Text(test.result); got != test.want {
			t.Errorf("Text = %q, want %q", got, test.want)
		}
	}
}

// Results are compact, and keep < > & as they are, as JSON.stringify does.
func TestCompactJSON(t *testing.T) {
	t.Parallel()
	if got := compactJSON(map[string]any{"a": "<b>&", "n": []int{1, 2}}); got != `{"a":"<b>&","n":[1,2]}` {
		t.Errorf("compactJSON = %s", got)
	}

	panics(t, "compactJSON of a channel", func() { compactJSON(make(chan int)) })
}
