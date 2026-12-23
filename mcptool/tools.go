package mcptool

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

// Register adds the tool to server, with the catalog of the functions in its description. Register
// after every function is added.
func (t *Tool) Register(server *mcp.Server) {
	schema := Object{"type": "object", "required": []string{"code"}, "properties": Object{
		"code": Object{"type": "string", "minLength": 1, "description": "JavaScript: a function body that returns the result, e.g. " + t.config.Example},
	}}
	mcp.AddTool(server, &mcp.Tool{Name: t.config.Global, Description: t.describe(), InputSchema: schema},
		func(ctx context.Context, request *mcp.CallToolRequest, in codeInput) (*mcp.CallToolResult, any, error) {
			if state := request.Params.RequestState; state != "" { // the person's answers to the program's questions
				return t.answered(state, request.Params.InputResponses), nil, nil
			}

			return t.ask(request, t.RunProgram(ctx, in.Code)), nil, nil
		})
}

type codeInput struct {
	Code string `json:"code"`
}

// describe is the tool's description: the intro, then one catalog line per function.
func (t *Tool) describe() string {
	var builder strings.Builder
	builder.WriteString(t.config.Intro)

	var minor []string

	for _, name := range t.names() {
		function := t.functions[name]

		call := function.Name + "(" + signature(function.Schema, false, t.config.Common...) + ")"
		if function.Minor {
			minor = append(minor, call)
			continue
		}

		builder.WriteString(call + " — " + function.Summary + "\n")
	}

	if len(minor) > 0 {
		builder.WriteString("Also: " + strings.Join(minor, ", ") + "\n")
	}

	if programs := t.programs(); len(programs) > 0 {
		builder.WriteString("Saved programs (" + t.config.Global + ".<name>(args); help(name) shows the code):\n")

		for _, program := range programs {
			builder.WriteString(program.Name + "(args) — " + cmp.Or(program.Description, "no description: see its help") + "\n")
		}
	}

	return strings.TrimSpace(builder.String())
}

// env is what a program reaches: the functions, their help, and calls that check their arguments
// first.
func (t *Tool) env() codemode.Env {
	programs := map[string]string{}
	for _, program := range t.programs() {
		programs[program.Name] = program.Code
	}

	return codemode.Env{
		Programs: programs,
		Global:   t.config.Global,
		Names:    t.names(),
		Help:     t.Help,
		Call: func(ctx context.Context, name string, args json.RawMessage) (string, error) {
			result := t.call(ctx, name, args)
			if result.IsError {
				return "", errors.New(text(result))
			}

			return text(result), nil
		},
	}
}

// RunProgram runs one program and returns its result.
func (t *Tool) RunProgram(ctx context.Context, code string) (result *mcp.CallToolResult) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = fail(fmt.Sprintf("internal error: %v", recovered))
		}
	}()

	if strings.TrimSpace(code) == "" {
		return fail("code is empty: send a function body such as " + t.config.Example)
	}

	out, err := codemode.Isolated(ctx, t.env(), t.config.Limits, code, t.config.Worker)
	if err != nil {
		return t.withImages(fail(err.Error()))
	}

	return t.withImages(ok(plain(out)))
}

// withImages adds the pictures the program's functions left to its result.
func (t *Tool) withImages(result *mcp.CallToolResult) *mcp.CallToolResult {
	if t.config.Images == nil {
		return result
	}

	for _, image := range t.config.Images() {
		result.Content = append(result.Content, &mcp.ImageContent{Data: image.Data, MIMEType: image.Type})
	}

	return result
}

// plain is a program's result as the model reads it: a returned string as its own text, not as a JSON
// string with every newline and quote escaped; a uniform list of flat objects as CSV (Table); anything
// else as the JSON it is.
func plain(out json.RawMessage) any {
	var text string
	if len(out) > 0 && out[0] == '"' && json.Unmarshal(out, &text) == nil {
		return text
	}

	if csvTable, ok := Table(out); ok {
		return csvTable
	}

	return out
}

// Table is out as CSV (a header, then a row each) when it is a list of two or more objects with the
// same keys and only strings, numbers, booleans or nulls for values: about 40% fewer tokens than JSON.
func Table(out json.RawMessage) (string, bool) {
	var rows []map[string]any
	if len(out) == 0 || out[0] != '[' || json.Unmarshal(out, &rows) != nil || len(rows) < 2 {
		return "", false
	}

	keys := orderedKeys(out)

	var builder strings.Builder

	writer := csv.NewWriter(&builder)
	writer.Write(keys)

	for _, row := range rows {
		values, ok := record(row, keys)
		if !ok {
			return "", false
		}

		writer.Write(values)
	}

	writer.Flush()

	return builder.String(), true
}

// record is row's values in the order of keys, if it has exactly those keys and only flat values.
func record(row map[string]any, keys []string) ([]string, bool) {
	if len(row) != len(keys) {
		return nil, false
	}

	values := make([]string, len(keys))
	for i, key := range keys {
		value, ok := row[key]
		if !ok {
			return nil, false
		}

		switch typed := value.(type) {
		case nil:
		case string:
			values[i] = typed
		case float64:
			values[i] = strconv.FormatFloat(typed, 'f', -1, 64)
		case bool:
			values[i] = strconv.FormatBool(typed)
		default:
			return nil, false
		}
	}

	return values, true
}

// orderedKeys are the keys of the first object in the JSON list out, in the order the program wrote
// them (a map has none).
func orderedKeys(out json.RawMessage) []string {
	decoder := json.NewDecoder(strings.NewReader(string(out)))
	decoder.Token() // [
	decoder.Token() // {

	var keys []string

	for decoder.More() {
		key, _ := decoder.Token()
		keys = append(keys, key.(string))

		var skip json.RawMessage
		decoder.Decode(&skip)
	}

	return keys
}
