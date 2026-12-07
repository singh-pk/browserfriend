package mcptool

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

const testVersion = "test"

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand {
		os.Exit(codemode.Serve(os.Stdin, os.Stdout, testVersion, os.Exit))
	}
	os.Exit(m.Run())
}

var testWorker = func() codemode.Worker {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	return codemode.Command(exe, testVersion)
}()

// fixture is a surface "ex" with a few functions, and the events it reports.
type fixture struct {
	s      *Tool
	cs     *mcp.ClientSession
	mu     sync.Mutex
	events []any
}

type noteIn struct {
	Text  string `json:"text"`
	Times int    `json:"times"`
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{}
	f.s = New(Config{
		Global: "ex", Intro: "Run a program.\nFunctions:\n", Example: "return ex.status()",
		Limits: codemode.Limits{Time: 30 * time.Second, Calls: 20, Result: 4 << 10, Parallel: 2},
		Worker: testWorker,
		Events: func() []any { f.mu.Lock(); defer f.mu.Unlock(); ev := f.events; f.events = nil; return ev },
	})
	Add(f.s, Func{Name: "status", Summary: "how things are", Desc: "The status.", Schema: S{"type": "object", "properties": S{}}},
		func(context.Context, struct{}) (any, error) { return map[string]any{"ok": true}, nil })
	Add(f.s, Func{Name: "note", Summary: "repeat a note", Desc: "Repeats text.", Schema: S{"type": "object", "required": []string{"text"}, "properties": S{
		"text":  S{"type": "string", "description": "What to repeat."},
		"times": S{"type": "integer", "minimum": 1, "default": 1},
	}}}, func(_ context.Context, in noteIn) (any, error) { return strings.Repeat(in.Text, in.Times), nil })
	Add(f.s, Func{Name: "fails", Summary: "fails", Desc: "Fails.", Schema: S{"type": "object", "properties": S{"how": S{"type": "string", "enum": []string{"said", "plain", "panic"}}}}},
		func(_ context.Context, in struct {
			How string `json:"how"`
		}) (any, error) {
			switch in.How {
			case "said":
				return nil, Shown("said plainly")
			case "panic":
				panic("boom")
			}
			return nil, errors.New("plain")
		})
	Add(f.s, Func{Name: "page_click", Summary: "click an element", Desc: "Clicks.", Schema: S{"type": "object", "required": []string{"ref"}, "properties": S{
		"ref": S{"type": "string"}, "opts": S{"type": "object", "properties": S{"double": S{"type": "boolean", "description": "Twice."}}},
	}}}, func(_ context.Context, in struct {
		Ref  string `json:"ref"`
		Opts struct {
			Double bool `json:"double"`
		} `json:"opts"`
	}) (any, error) {
		return "clicked " + in.Ref, nil
	})
	m := mcp.NewServer(&mcp.Implementation{Name: "ex", Version: testVersion}, nil)
	f.s.Register(m)
	ct, st := mcp.NewInMemoryTransports()
	ss, err := m.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	f.cs, err = mcp.NewClient(&mcp.Implementation{Name: "client"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.cs.Close() })
	return f
}

func (f *fixture) call(t *testing.T, tool string, args map[string]any) (string, bool) {
	t.Helper()
	r, err := f.cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, c := range r.Content {
		texts = append(texts, c.(*mcp.TextContent).Text)
	}
	return strings.Join(texts, "\n"), r.IsError
}

func (f *fixture) program(t *testing.T, code string) (string, bool) {
	t.Helper()
	return f.call(t, "ex", map[string]any{"code": code})
}

// The model sees one tool, listing the functions with their signatures.
func TestOneTool(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	res, err := f.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 1 || res.Tools[0].Name != "ex" {
		t.Fatalf("tools %v", res.Tools)
	}
	d := res.Tools[0].Description
	if !strings.HasPrefix(d, "Run a program.") || !strings.Contains(d, "note({text, times?: int}) — repeat a note") || !strings.Contains(d, "page_click({ref, opts?: {...}}) — click an element") {
		t.Errorf("description:\n%s", d)
	}
}

// A program combines calls with their defaults filled in.
func TestProgramCombines(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	out, isErr := f.program(t, `const s = ex.status(); return {ok: s.ok, twice: ex.note({text: "ab", times: 2}), once: ex.note({text: "c"}), b: ex.batch([["note", {text: "x"}], ["nope", {}]])}`)
	if isErr || !strings.Contains(out, `"twice":"abab"`) || !strings.Contains(out, `"once":"c"`) || !strings.Contains(out, `{"ok":"x"}`) || !strings.Contains(out, "close names") {
		t.Fatalf("%s %v", out, isErr)
	}
}

// A returned string is its own text; anything else is JSON.
func TestResults(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if out, _ := f.program(t, `return "line one\n\"two\""`); out != "line one\n\"two\"" {
		t.Errorf("text result %q", out)
	}
	if out, _ := f.program(t, `return ex.status()`); out != `{"ok":true}` {
		t.Errorf("JSON result %s", out)
	}
	if out, isErr := f.program(t, "  "); !isErr || !strings.Contains(out, "return ex.status()") {
		t.Errorf("empty program: %s", out)
	}
}

// Calls that fail say why in the right words, and a panicking handler fails only its call.
func TestFailures(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for how, want := range map[string]string{"said": "said plainly", "plain": "Error: plain", "panic": "Error: boom"} {
		out, isErr := f.program(t, `return ex.fails({how: "`+how+`"})`)
		if !isErr || !strings.Contains(out, want) || strings.Contains(out, "Error: "+want) && how == "said" {
			t.Errorf("%s: %s", how, out)
		}
	}
	direct := f.s.call(t.Context(), "fails", json.RawMessage(`{"how":"panic"}`))
	if !direct.IsError || Text(direct) != "Error: boom" {
		t.Errorf("direct call: %s", Text(direct))
	}
	if out, _ := f.program(t, `return ex.status()`); !strings.Contains(out, `"ok":true`) {
		t.Errorf("after the panics: %s", out)
	}
}

// Arguments are checked against the schema, with the function's help in the refusal; an action is
// unknown name gets the closest names.
func TestArgumentsCheckedAndRefusals(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	out, isErr := f.program(t, `return ex.note({times: 0})`)
	if !isErr || !strings.Contains(out, "note: invalid arguments") || !strings.Contains(out, `ex.note({text, times?: int})`) || !strings.Contains(out, "- text: What to repeat.") {
		t.Errorf("bad arguments: %s", out)
	}
	if out, isErr := f.program(t, `return ex.notes({text: "a"})`); !isErr || !strings.Contains(out, `close names: note`) {
		t.Errorf("near miss: %s", out)
	}
	if out, isErr := f.program(t, `return ex.zzzzzzzzzz()`); !isErr || !strings.Contains(out, "the ex description lists them all") {
		t.Errorf("far miss: %s", out)
	}
	if out, isErr := f.program(t, `return ex.page_click({ref: "e1"})`); isErr || out != "clicked e1" {
		t.Errorf("click: %s", out)
	}
	if out, isErr := f.program(t, `return ex.page_click()`); !isErr || !strings.Contains(out, `ex.page_click({ref, opts?: {double?: bool}})`) || !strings.Contains(out, "- opts.double: Twice.") {
		t.Errorf("click without arguments: %s", out)
	}
	if res := f.s.call(t.Context(), "note", json.RawMessage(`[1]`)); !res.IsError || !strings.Contains(Text(res), "one JSON object") {
		t.Errorf("not an object: %s", Text(res))
	}
	if res := f.s.funcs["note"].run(t.Context(), json.RawMessage(`{"text": 3}`)); !res.IsError || !strings.HasPrefix(Text(res), "arguments for note: ") {
		t.Errorf("undecodable: %s", Text(res))
	}
	if h, err := f.s.Help("ex.note"); err != nil || !strings.HasPrefix(h, "ex.note({text, times?: int})\nRepeats text.") {
		t.Errorf("Help = %q, %v", h, err)
	}
	if _, err := f.s.Help("nope"); err == nil {
		t.Error("help for an unknown name")
	}
}

// Finished background work comes after a result, once.
func TestEvents(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.mu.Lock()
	f.events = []any{map[string]any{"event": "done"}}
	f.mu.Unlock()
	if out, _ := f.program(t, `return 1`); out != "1\n"+`{"events":[{"event":"done"}]}` {
		t.Errorf("with events: %q", out)
	}
	if out, _ := f.program(t, `return ex.page_click({ref: "e1"})`); out != "clicked e1" {
		t.Errorf("events announced twice: %q", out)
	}
}

// Misconfiguration is a programming error, found at once.
func TestMisuse(t *testing.T) {
	t.Parallel()
	panics := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s did not panic", name)
			}
		}()
		fn()
	}
	ok := Config{Global: "ex", Example: "return ex.a()", Limits: codemode.Limits{Time: time.Second, Calls: 1, Result: 1, Parallel: 1}, Worker: testWorker}
	for name, mess := range map[string]func(*Config){
		"without a worker":         func(c *Config) { c.Worker = codemode.Worker{} },
		"with a global not a name": func(c *Config) { c.Global = "Ex" },
		"without an example":       func(c *Config) { c.Example = "" },
		"with no time":             func(c *Config) { c.Limits.Time = 0 },
		"with no parallel calls":   func(c *Config) { c.Limits.Parallel = 0 },
	} {
		c := ok
		mess(&c)
		panics("New "+name, func() { New(c) })
	}
	s := New(ok)
	none := func(context.Context, struct{}) (any, error) { return nil, nil }
	for _, bad := range []string{"", "ex.a", "A", "1a", "a-b"} {
		panics("Add "+bad, func() { Add(s, Func{Name: bad, Schema: S{"type": "object"}}, none) })
	}
	Add(s, Func{Name: "a", Schema: S{"type": "object"}}, none)
	panics("Add twice", func() { Add(s, Func{Name: "a", Schema: S{"type": "object"}}, none) })
	panics("a bad schema", func() { Add(s, Func{Name: "b", Schema: S{"type": 3}}, none) })
	if res := s.call(t.Context(), "a", nil); res.IsError || Text(res) != "null" {
		t.Errorf("no hooks: %s", Text(res))
	}
	if Text(nil) != "" || Text(&mcp.CallToolResult{}) != "" {
		t.Error("Text of nothing")
	}
}

func TestClosest(t *testing.T) {
	t.Parallel()
	all := []string{"ledger_query", "queue_list", "page_click", "page_type", "status"}
	for name, want := range map[string]string{"ledger": "ledger_query", "page_clik": "page_click,page_type", "stat": "status", "xyzzy_frob": ""} {
		if got := strings.Join(closest(name, all, 2), ","); got != want {
			t.Errorf("closest(%s) = %s, want %s", name, got, want)
		}
	}
}

func TestSignature(t *testing.T) {
	t.Parallel()
	schema := S{"type": "object", "required": []any{"b", "a"}, "properties": S{
		"a": S{"type": "string"}, "b": S{"type": "integer"}, "c": S{"type": "string", "enum": []string{"1", "2", "3", "4", "5", "6"}},
		"d": S{"type": []string{"number", "null"}}, "e": S{"type": "array", "items": S{"type": "object", "properties": S{"x": S{"type": "boolean"}}}},
		"f": S{"type": "array", "items": S{}},
	}}
	if got := signature(schema, false); got != "{b: int, a, c?: 1|2|3|..., d?: number, e?: [{...}], f?: [string]}" {
		t.Errorf("compact %s", got)
	}
	if got := signature(schema, true); got != "{b: int, a, c?: 1|2|3|4|5|6, d?: number, e?: [{x?: bool}], f?: [string]}" {
		t.Errorf("full %s", got)
	}
	if signature(S{"type": "object"}, true) != "" {
		t.Error("no properties")
	}
}

func TestCompactJSON(t *testing.T) {
	t.Parallel()
	if got := compactJSON(map[string]string{"a": "<b>&"}); got != `{"a":"<b>&"}` {
		t.Errorf("compactJSON = %s", got)
	}
}
