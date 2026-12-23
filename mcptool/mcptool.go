// Package mcptool is one MCP tool over many functions: it runs a model's short JavaScript program
// (through codemode) that calls the functions as <Global>.<name>({...}). Each Func is registered with
// its catalog line, description and input schema; calls are checked against the schema, and no
// handler can crash the server.
package mcptool

import (
	"context"
	"encoding/json"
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
	Minor       bool   // rarely needed: the catalog names it on one line with the others, its help says more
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
	// Programs are the saved programs, asked for at each program and in the description. A name
	// that is also a function's is left out.
	Programs func() []Program
	// Common are the optional parameters every function takes (e.g. tab): the catalog leaves them out of
	// each line, so the intro should name them once. Help still shows them.
	Common []string
	// Questions are the yes-or-no questions the functions left for the person since they were last
	// asked for; the tool asks them in the person's AI app after each program, when the client can.
	// Answer takes each answer: Yes, No or Unasked. Set both or neither.
	Questions func() []Question
	Answer    func(id, answer string)
	// Images are the pictures the functions left for the model to look at, added to the program's result.
	Images func() []Image
}

// Image is a picture in a program's result.
type Image struct {
	Data []byte
	Type string // its MIME type, such as image/jpeg
}

// Program is a saved program: a function body a program calls as <Global>.<Name>(args), which gets
// its argument object as args.
type Program struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Code        string `json:"code"`
}

// programs are the saved programs whose names are no function's.
func (t *Tool) programs() []Program {
	if t.config.Programs == nil {
		return nil
	}

	return slices.DeleteFunc(t.config.Programs(), func(program Program) bool { return t.functions[program.Name] != nil })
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
	waiting   waiting // results waiting for the person's answers (ask)
}

// New is a tool for config with no functions yet. Global (a function-like name), Example, Limits and
// Worker are required.
func New(config Config) *Tool {
	limits := config.Limits
	if !validName(config.Global) || config.Example == "" || limits.Time <= 0 || limits.Calls <= 0 || limits.Result <= 0 || limits.Parallel <= 0 || config.Worker.Start == nil {
		panic("mcptool.New: Global, Example, Limits and Worker are required")
	}

	if (config.Questions == nil) != (config.Answer == nil) {
		panic("mcptool.New: set Questions and Answer, or neither")
	}

	return &Tool{config: config, functions: map[string]*function{}}
}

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

// text is a result's first text.
func text(result *mcp.CallToolResult) string {
	if result != nil && len(result.Content) > 0 {
		if content, ok := result.Content[0].(*mcp.TextContent); ok {
			return content.Text
		}
	}

	return ""
}

// Add registers a function. Its arguments decode into In. A handler's error is shown to the model as
// its message, so say what to do next; a handler's panic fails only its call.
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
				result = fail(fmt.Sprintf("internal error: %v", recovered))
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
			return fail(err.Error())
		}

		return ok(data)
	}
	tool.functions[definition.Name] = &function{Func: definition, resolved: resolve(definition.Name, definition.Schema), run: run}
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
