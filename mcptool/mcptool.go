// Package mcptool is one MCP tool over many functions: it runs a model's short JavaScript program
// (through codemode) that calls the functions as <Global>.<name>({...}). Each Func is registered with
// its catalog line, description and input schema; calls are checked against the schema, and no
// handler can crash the server.
package mcptool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

// Object is a JSON Schema fragment.
type Object = map[string]any

// Func is one function the model can call, as it sees it.
type Func struct {
	Name        string // e.g. snapshot: lowercase letters, digits and _
	Summary     string // one line for the catalog
	Description string // the full description, in its help
	Schema      Object // the input schema: an object
}

// Config sets up the tool.
type Config struct {
	Global  string          // the tool's name and the programs' global, e.g. bf (required)
	Intro   string          // opens the tool's description; the catalog of the functions follows
	Example string          // a short program, e.g. return bf.snapshot() (required)
	Limits  codemode.Limits // every limit above zero (required)
	Worker  codemode.Worker // starts the process each program runs in (required)
	// Events are the background work finished since the last result, added to each tool result.
	Events func() []any
}

// function is a registered Func: its resolved schema and its handler.
type function struct {
	Func
	valid *jsonschema.Resolved
	run   func(ctx context.Context, args json.RawMessage) *mcp.CallToolResult
}

// Tool is the MCP tool over the registered functions.
type Tool struct {
	cfg   Config
	funcs map[string]*function
}

// New is a tool for cfg with no functions yet. Global (a function-like name), Example, Limits and
// Worker are required.
func New(cfg Config) *Tool {
	l := cfg.Limits
	if !validName(cfg.Global) || cfg.Example == "" || l.Time <= 0 || l.Calls <= 0 || l.Result <= 0 || l.Parallel <= 0 || cfg.Worker.Start == nil {
		panic("mcptool.New: Global, Example, Limits and Worker are required")
	}
	return &Tool{cfg: cfg, funcs: map[string]*function{}}
}

// failure is an error whose message is shown as it is.
type failure string

func (f failure) Error() string { return string(f) }

// Shown is an error whose message the model reads as it is, with no "Error: " before it.
func Shown(msg string) error { return failure(msg) }

// ok is data as compact JSON (the model reads every byte), or a string as its own text.
func ok(data any) *mcp.CallToolResult {
	text, isString := data.(string)
	if !isString {
		text = compactJSON(data)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func fail(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: msg}}, IsError: true}
}

// compactJSON is v as compact JSON, without the HTML escaping JSON.stringify doesn't do either.
func compactJSON(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Text is a result's first text.
func Text(res *mcp.CallToolResult) string {
	if res != nil && len(res.Content) > 0 {
		if t, ok := res.Content[0].(*mcp.TextContent); ok {
			return t.Text
		}
	}
	return ""
}

// Add registers a function. Its arguments decode into In; a handler's panic fails the call.
func Add[In any](t *Tool, def Func, handle func(ctx context.Context, in In) (any, error)) {
	if !validName(def.Name) {
		panic(fmt.Sprintf("mcptool.Add: %q is not a function name (lowercase letters, digits and _)", def.Name))
	}
	if _, dup := t.funcs[def.Name]; dup {
		panic(fmt.Sprintf("mcptool.Add: %s registered twice", def.Name))
	}

	run := func(ctx context.Context, args json.RawMessage) (res *mcp.CallToolResult) {
		defer func() {
			if r := recover(); r != nil {
				res = fail(fmt.Sprintf("Error: %v", r))
			}
		}()
		var in In
		if len(args) > 0 && string(args) != "null" {
			if err := json.Unmarshal(args, &in); err != nil {
				return fail("arguments for " + def.Name + ": " + err.Error())
			}
		}
		data, err := handle(ctx, in)
		if err != nil {
			return fail(errText(err))
		}
		return ok(data)
	}
	t.funcs[def.Name] = &function{Func: def, valid: resolve(def.Name, def.Schema), run: run}
}

// errText is a handler's error as the model reads it.
func errText(err error) string {
	var f failure
	if errors.As(err, &f) {
		return string(f)
	}
	return "Error: " + err.Error()
}

// lookup is the registered function the model names (with the global before it or not), or nil.
func (t *Tool) lookup(name string) *function {
	return t.funcs[t.short(name)]
}

func (t *Tool) short(name string) string { return strings.TrimPrefix(name, t.cfg.Global+".") }

// names are the registered functions, sorted.
func (t *Tool) names() []string { return slices.Sorted(maps.Keys(t.funcs)) }

// call runs the function the model names on args, checked against its schema first.
func (t *Tool) call(ctx context.Context, name string, args json.RawMessage) *mcp.CallToolResult {
	f := t.lookup(name)
	if f == nil {
		return fail(t.unknown(name).Error())
	}
	args, err := t.check(f, args)
	if err != nil {
		return fail(err.Error())
	}
	return f.run(ctx, args)
}

// withEvents adds the finished background work not yet announced to a result.
func (t *Tool) withEvents(res *mcp.CallToolResult) *mcp.CallToolResult {
	if t.cfg.Events == nil {
		return res
	}
	if ev := t.cfg.Events(); len(ev) > 0 {
		res.Content = append(res.Content, &mcp.TextContent{Text: compactJSON(map[string]any{"events": ev})})
	}
	return res
}

// validName says name is a function's (or the global's) name: lowercase letters, digits and _,
// starting with a letter, so lookups that strip the prefix find it.
func validName(name string) bool {
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}
