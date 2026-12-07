// Package mcpsurface is a product's MCP surface of two tools over its many engine functions: a code
// tool (named Global, e.g. rf) that runs a model's short JavaScript program over the code functions
// (reads, checks and the engine's own records, through codemode), and an action tool (Global_act) that
// takes one action per call (a page step, a send, a settings change), so the model
// sees each result before the next. Each function is registered with its class, catalog line, full
// description and input schema; calls are checked against the schema, gated and recorded through the
// product's hooks, and no handler can crash the server (the hooks run outside that guard: a panic in one is the product's bug). Every word the model reads about the product
// comes from the product.
package mcpsurface

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
	"github.com/singh-pk/browserfriend/textutil"
)

// S is a JSON Schema fragment.
type S = map[string]any

// A Class says how the model reaches a function: in programs (Code) or one per action call (Act).
type Class int

// The classes.
const (
	Code Class = iota + 1
	Act
)

// Tool is one engine function as the model sees it.
type Tool struct {
	Name    string // without the product's prefix, e.g. queue_list: lowercase letters, digits and _, not "act"
	Class   Class
	Summary string // one line for the catalog
	Desc    string // the full description, in its help
	Schema  S      // the input schema: an object
}

// Call is one function call a program made (Tool: <Global>_<name>), with its checked arguments.
type Call struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

// Program is what Record gets for a program: the calls it made.
type Program struct {
	Calls []Call `json:"calls"`
}

// Config is the product's side of the surface.
type Config struct {
	Global string // the programs' global and the tools' prefix: rf runs programs, rf_act actions, rf_<name> names a function
	// CodeIntro and ActIntro open the two tools' descriptions; the catalog of their functions follows.
	CodeIntro, ActIntro string
	Example             string          // a program that starts a session, e.g. return rf.status() (required)
	ActExample          string          // an action's name, e.g. page_click (required)
	Limits              codemode.Limits // every limit above zero (required)
	Worker              codemode.Worker // starts the process each program runs in (required)
	Now                 func() time.Time
	// Gate runs before every function call (name <Global>_<name>, as Record gets it): a message fails
	// the call with it (the data was deleted, the licence is not valid). Nil lets every call run.
	Gate func(ctx context.Context, name string) string
	// Shown says a handler's error in the product's words ("" for the default "Error: <err>"). Errors
	// made with Shown are shown as they are without it.
	Shown func(err error) string
	// Record notes a finished call (name <Global>_<name>, its decoded input) or program (name Global, a
	// Program), with the bytes the model got: none for a call inside a program, whose result carries
	// what the model got. Nil records nothing.
	Record func(ctx context.Context, name string, in any, started, ended time.Time, bytes int, isErr bool)
	// Hints rewrite text in every result, as plain text and inside JSON strings (e.g. a shared error in
	// the product's words). When one hint's text is inside another's, the one first in sorted order wins.
	Hints map[string]string
	// UntrustedNote is added to a program's result when a call it made returned {"untrusted": true}.
	UntrustedNote string
	// Events are the background work finished since the last result, added to each tool result.
	Events func() []any
}

type tool struct {
	Tool
	in    reflect.Type
	valid *jsonschema.Resolved
	run   func(ctx context.Context, args json.RawMessage) *mcp.CallToolResult
}

// Surface is the registered functions and the two tools over them.
type Surface struct {
	cfg       Config
	tools     map[string]*tool
	textHints *strings.Replacer
	jsonHints *strings.Replacer
}

// New is an empty surface for cfg. Global (a name like a tool's), Example, ActExample, Limits, Worker
// and Now are required.
func New(cfg Config) *Surface {
	l := cfg.Limits
	if !validName(cfg.Global) || cfg.Example == "" || cfg.ActExample == "" || l.Time <= 0 || l.Calls <= 0 || l.Result <= 0 || l.Parallel <= 0 || cfg.Worker.Start == nil || cfg.Now == nil {
		panic("mcpsurface.New: Global, Example, ActExample, Limits, Worker and Now are required")
	}
	var text, js []string
	for _, old := range slices.Sorted(mapsKeys(cfg.Hints)) {
		text = append(text, old, cfg.Hints[old])
		js = append(js, jsonInner(old), jsonInner(cfg.Hints[old]))
	}
	return &Surface{cfg: cfg, tools: map[string]*tool{}, textHints: strings.NewReplacer(text...), jsonHints: strings.NewReplacer(js...)}
}

func mapsKeys(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// jsonInner is s as it appears inside a JSON string, without the quotes.
func jsonInner(s string) string {
	b := textutil.Marshal(s, "")
	return string(b[1 : len(b)-1])
}

// failure is an error whose message is shown as it is.
type failure string

func (f failure) Error() string { return string(f) }

// Shown is an error whose message the model reads as it is, with no "Error: " before it.
func Shown(msg string) error { return failure(msg) }

// ShownErr is v, or err as an error shown as it is.
func ShownErr[T any](v T, err error) (any, error) {
	if err != nil {
		return nil, failure(err.Error())
	}
	return v, nil
}

// ok is data as compact JSON (every byte is read by the model), or a string as its own text.
func (s *Surface) ok(data any) *mcp.CallToolResult {
	text, isString := data.(string)
	if !isString {
		text = s.jsonHints.Replace(string(textutil.Marshal(data, "")))
	} else {
		text = s.textHints.Replace(text)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func (s *Surface) fail(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s.textHints.Replace(msg)}}, IsError: true}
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

type programKey struct{}

// InProgram says the call runs inside a program: the program's result, not the call's, goes to the
// model.
func InProgram(ctx context.Context) bool { return ctx.Value(programKey{}) != nil }

// Add registers a function. Its arguments decode into In; a handler's panic fails the call.
func Add[In any](s *Surface, t Tool, fn func(ctx context.Context, in In) (any, error)) {
	if !validName(t.Name) || t.Name == "act" || strings.HasPrefix(t.Name, s.cfg.Global+"_") {
		panic(fmt.Sprintf("mcpsurface.Add: %q is not a function name (lowercase letters, digits and _, without the prefix)", t.Name))
	}
	if t.Class != Code && t.Class != Act {
		panic(fmt.Sprintf("mcpsurface.Add: %s has no class", t.Name))
	}
	if _, dup := s.tools[t.Name]; dup {
		panic(fmt.Sprintf("mcpsurface.Add: %s registered twice", t.Name))
	}
	run := func(ctx context.Context, in In) (res *mcp.CallToolResult) {
		started := s.cfg.Now()
		defer func() { s.record(ctx, s.cfg.Global+"_"+t.Name, in, started, res) }()
		if s.cfg.Gate != nil {
			if msg := s.cfg.Gate(ctx, s.cfg.Global+"_"+t.Name); msg != "" {
				return s.fail(msg)
			}
		}
		defer func() {
			if r := recover(); r != nil {
				res = s.fail(fmt.Sprintf("Error: %v", r))
			}
		}()
		data, err := fn(ctx, in)
		if err != nil {
			return s.fail(s.errText(err))
		}
		return s.ok(data)
	}
	s.tools[t.Name] = &tool{Tool: t, in: reflect.TypeFor[In](), valid: resolve(t.Name, t.Schema), run: func(ctx context.Context, args json.RawMessage) *mcp.CallToolResult {
		var in In
		if len(args) > 0 && string(args) != "null" {
			if err := json.Unmarshal(args, &in); err != nil {
				return s.fail("arguments for " + t.Name + ": " + err.Error())
			}
		}
		return run(ctx, in)
	}}
}

// errText is a handler's error as the model reads it.
func (s *Surface) errText(err error) string {
	var f failure
	if errors.As(err, &f) {
		return string(f)
	}
	if s.cfg.Shown != nil {
		if msg := s.cfg.Shown(err); msg != "" {
			return msg
		}
	}
	return "Error: " + err.Error()
}

// record notes a call with the bytes the model got from it.
func (s *Surface) record(ctx context.Context, name string, in any, started time.Time, res *mcp.CallToolResult) {
	if s.cfg.Record == nil {
		return
	}
	n, isErr := 0, false
	if res != nil {
		isErr = res.IsError
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok && !InProgram(ctx) {
				n += len(t.Text)
			}
		}
	}
	s.cfg.Record(ctx, name, in, started, s.cfg.Now(), n, isErr)
}

// lookup is the registered function the model names (with the prefix or the global before it or not),
// or nil.
func (s *Surface) lookup(name string) *tool {
	return s.tools[s.short(name)]
}

func (s *Surface) short(name string) string {
	return strings.TrimPrefix(strings.TrimPrefix(name, s.cfg.Global+"."), s.cfg.Global+"_")
}

// Tool is the registered function the model names, if any.
func (s *Surface) Tool(name string) (Tool, bool) {
	if t := s.lookup(name); t != nil {
		return t.Tool, true
	}
	return Tool{}, false
}

// Tools are the registered functions, by name.
func (s *Surface) Tools() []Tool {
	var out []Tool
	for _, n := range slices.Sorted(s.keys()) {
		out = append(out, s.tools[n].Tool)
	}
	return out
}

func (s *Surface) keys() func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range s.tools {
			if !yield(k) {
				return
			}
		}
	}
}

// Names are the registered functions of a class, sorted.
func (s *Surface) Names(c Class) []string {
	var out []string
	for n, t := range s.tools {
		if t.Class == c {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// Call runs the function the model names on args, as the action tool does: checked against its schema
// first, recorded with the bytes the result carries.
func (s *Surface) Call(ctx context.Context, name string, args json.RawMessage) *mcp.CallToolResult {
	t := s.lookup(name)
	if t == nil {
		return s.fail(s.unknown(name).Error())
	}
	args, err := t.check(args, s)
	if err != nil {
		return s.fail(err.Error())
	}
	return t.run(ctx, args)
}

// withEvents adds the finished background work not yet announced to a result.
func (s *Surface) withEvents(res *mcp.CallToolResult) *mcp.CallToolResult {
	if s.cfg.Events == nil {
		return res
	}
	if ev := s.cfg.Events(); len(ev) > 0 {
		res.Content = append(res.Content, &mcp.TextContent{Text: string(textutil.Marshal(map[string]any{"events": ev}, ""))})
	}
	return res
}

// Gap is a function whose schema and input type disagree.
type Gap struct {
	Tool    string
	In      reflect.Type
	Missing []string // fields the input takes that the schema leaves out (its help does not say them)
	Extra   []string // properties in the schema that no field takes (they are dropped)
}

// Gaps lists the functions whose input struct and schema disagree. Inputs that are not structs (a map
// takes any key) are skipped.
func (s *Surface) Gaps() []Gap {
	var out []Gap
	for _, n := range slices.Sorted(s.keys()) {
		t := s.tools[n]
		if t.in.Kind() != reflect.Struct {
			continue
		}
		fields := jsonFields(t.in)
		props, _ := t.Schema["properties"].(S)
		g := Gap{Tool: n, In: t.in}
		for f := range fields {
			if _, ok := props[f]; !ok {
				g.Missing = append(g.Missing, f)
			}
		}
		for p := range props {
			if !fields[p] {
				g.Extra = append(g.Extra, p)
			}
		}
		slices.Sort(g.Missing)
		slices.Sort(g.Extra)
		if len(g.Missing)+len(g.Extra) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// jsonFields are the JSON names of a struct's fields, embedded structs' included.
func jsonFields(t reflect.Type) map[string]bool {
	out := map[string]bool{}
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case name == "-" || !f.IsExported() && !f.Anonymous:
		case f.Anonymous && name == "":
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				for k := range jsonFields(ft) {
					out[k] = true
				}
			}
		case name == "":
			out[f.Name] = true
		default:
			out[name] = true
		}
	}
	return out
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
