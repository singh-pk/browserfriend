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
	resolved *jsonschema.Resolved
	run      func(ctx context.Context, args json.RawMessage) *mcp.CallToolResult
}

// Tool is the MCP tool over the registered functions.
type Tool struct {
	config    Config
	functions map[string]*function
}

// New is a tool for config with no functions yet. Global (a function-like name), Example, Limits and
// Worker are required.
func New(config Config) *Tool {
	limits := config.Limits
	if !validName(config.Global) || config.Example == "" || limits.Time <= 0 || limits.Calls <= 0 || limits.Result <= 0 || limits.Parallel <= 0 || config.Worker.Start == nil {
		panic("mcptool.New: Global, Example, Limits and Worker are required")
	}

	return &Tool{config: config, functions: map[string]*function{}}
}

// failure is an error whose message is shown as it is.
type failure string

func (f failure) Error() string { return string(f) }

// Shown is an error whose message the model reads as it is, with no "Error: " before it.
func Shown(message string) error { return failure(message) }

// ok is data as compact JSON (the model reads every byte), or a string as its own text.
func ok(data any) *mcp.CallToolResult {
	text, isString := data.(string)
	if !isString {
		text = compactJSON(data)
	}

	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func fail(message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: message}}, IsError: true}
}

// compactJSON is value as compact JSON, without the HTML escaping JSON.stringify doesn't do either.
func compactJSON(value any) string {
	var builder strings.Builder
	encoder := json.NewEncoder(&builder)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		panic(err)
	}

	return strings.TrimSuffix(builder.String(), "\n")
}

// Text is a result's first text.
func Text(result *mcp.CallToolResult) string {
	if result != nil && len(result.Content) > 0 {
		if content, ok := result.Content[0].(*mcp.TextContent); ok {
			return content.Text
		}
	}

	return ""
}

// Add registers a function. Its arguments decode into In; a handler's panic fails the call.
func Add[In any](tool *Tool, definition Func, handle func(ctx context.Context, in In) (any, error)) {
	if !validName(definition.Name) {
		panic(fmt.Sprintf("mcptool.Add: %q is not a function name (lowercase letters, digits and _)", definition.Name))
	}

	if _, duplicate := tool.functions[definition.Name]; duplicate {
		panic(fmt.Sprintf("mcptool.Add: %s registered twice", definition.Name))
	}

	run := func(ctx context.Context, args json.RawMessage) (result *mcp.CallToolResult) {
		defer func() {
			if recovered := recover(); recovered != nil {
				result = fail(fmt.Sprintf("Error: %v", recovered))
			}
		}()

		var in In
		if len(args) > 0 && string(args) != "null" {
			if err := json.Unmarshal(args, &in); err != nil {
				return fail("arguments for " + definition.Name + ": " + err.Error())
			}
		}

		data, err := handle(ctx, in)
		if err != nil {
			return fail(errText(err))
		}

		return ok(data)
	}
	tool.functions[definition.Name] = &function{Func: definition, resolved: resolve(definition.Name, definition.Schema), run: run}
}

// errText is a handler's error as the model reads it.
func errText(err error) string {
	var shown failure
	if errors.As(err, &shown) {
		return string(shown)
	}

	return "Error: " + err.Error()
}

// lookup is the registered function the model names (with the global before it or not), or nil.
func (t *Tool) lookup(name string) *function {
	return t.functions[t.short(name)]
}

func (t *Tool) short(name string) string { return strings.TrimPrefix(name, t.config.Global+".") }

// names are the registered functions, sorted.
func (t *Tool) names() []string { return slices.Sorted(maps.Keys(t.functions)) }

// call runs the function the model names on args, checked against its schema first.
func (t *Tool) call(ctx context.Context, name string, args json.RawMessage) *mcp.CallToolResult {
	function := t.lookup(name)
	if function == nil {
		return fail(t.unknown(name).Error())
	}

	args, err := t.check(function, args)
	if err != nil {
		return fail(err.Error())
	}

	return function.run(ctx, args)
}

// withEvents adds the finished background work not yet announced to a result.
func (t *Tool) withEvents(result *mcp.CallToolResult) *mcp.CallToolResult {
	if t.config.Events == nil {
		return result
	}

	if events := t.config.Events(); len(events) > 0 {
		result.Content = append(result.Content, &mcp.TextContent{Text: compactJSON(map[string]any{"events": events})})
	}

	return result
}

// validName says name is a function's (or the global's) name: lowercase letters, digits and _,
// starting with a letter, so lookups that strip the prefix find it.
func validName(name string) bool {
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return false
	}

	for _, character := range name {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '_' {
			return false
		}
	}

	return true
}
