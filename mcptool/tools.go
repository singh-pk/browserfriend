package mcptool

import (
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

// Register adds the tool to m, with the catalog of the functions in its description. Register after
// every function is added.
func (t *Tool) Register(m *mcp.Server) {
	schema := Object{"type": "object", "required": []string{"code"}, "properties": Object{
		"code": Object{"type": "string", "minLength": 1, "description": "JavaScript: a function body that returns the result, e.g. " + t.cfg.Example},
	}}
	mcp.AddTool(m, &mcp.Tool{Name: t.cfg.Global, Description: t.describe(), InputSchema: schema},
		func(ctx context.Context, _ *mcp.CallToolRequest, in codeIn) (*mcp.CallToolResult, any, error) {
			return t.withEvents(t.RunProgram(ctx, in.Code)), nil, nil
		})
}

type codeIn struct {
	Code string `json:"code"`
}

// describe is the tool's description: the intro, then one catalog line per function.
func (t *Tool) describe() string {
	var b strings.Builder
	b.WriteString(t.cfg.Intro)
	for _, n := range t.names() {
		b.WriteString(line(t.funcs[n]) + "\n")
	}
	return strings.TrimSpace(b.String())
}

// env is what a program reaches: the functions, their help, and calls that check their arguments
// first.
func (t *Tool) env() codemode.Env {
	return codemode.Env{
		Global: t.cfg.Global,
		Names:  t.names(),
		Lookup: func(name string) error {
			if t.lookup(name) == nil {
				return t.unknown(name)
			}
			return nil
		},
		Help: t.Help,
		Call: func(ctx context.Context, name string, args json.RawMessage) (string, error) {
			res := t.call(ctx, name, args)
			if res.IsError {
				return "", errors.New(Text(res))
			}
			return Text(res), nil
		},
	}
}

// RunProgram runs one program and returns its result.
func (t *Tool) RunProgram(ctx context.Context, code string) (res *mcp.CallToolResult) {
	defer func() {
		if r := recover(); r != nil {
			res = fail(fmt.Sprintf("Error: %v", r))
		}
	}()
	if strings.TrimSpace(code) == "" {
		return fail("code is empty: send a function body such as " + t.cfg.Example)
	}
	out, err := codemode.Isolated(ctx, t.env(), t.cfg.Limits, code, t.cfg.Worker)
	if err != nil {
		return fail(err.Error())
	}
	return ok(plain(out))
}

// plain is a program's result as the model reads it: a returned string as its own text, not as a JSON
// string with every newline and quote escaped; a uniform list of flat objects as CSV (table); anything
// else as the JSON it is.
func plain(out json.RawMessage) any {
	var text string
	if len(out) > 0 && out[0] == '"' && json.Unmarshal(out, &text) == nil {
		return text
	}
	if t, ok := table(out); ok {
		return t
	}
	return out
}

// table is out as CSV (a header, then a row each) when it is a list of two or more objects with the
// same keys and only strings, numbers, booleans or nulls for values: about 40% fewer tokens than JSON.
func table(out json.RawMessage) (string, bool) {
	var rows []map[string]any
	if len(out) == 0 || out[0] != '[' || json.Unmarshal(out, &rows) != nil || len(rows) < 2 {
		return "", false
	}
	keys := orderedKeys(out)
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.Write(keys)
	for _, r := range rows {
		rec, ok := record(r, keys)
		if !ok {
			return "", false
		}
		w.Write(rec)
	}
	w.Flush()
	return b.String(), true
}

// record is row's values in the order of keys, if it has exactly those keys and only flat values.
func record(row map[string]any, keys []string) ([]string, bool) {
	if len(row) != len(keys) {
		return nil, false
	}
	rec := make([]string, len(keys))
	for i, k := range keys {
		v, ok := row[k]
		if !ok {
			return nil, false
		}
		switch x := v.(type) {
		case nil:
		case string:
			rec[i] = x
		case float64:
			rec[i] = strconv.FormatFloat(x, 'f', -1, 64)
		case bool:
			rec[i] = strconv.FormatBool(x)
		default:
			return nil, false
		}
	}
	return rec, true
}

// orderedKeys are the keys of the first object in the JSON list out, in the order the program wrote
// them (a map has none).
func orderedKeys(out json.RawMessage) []string {
	d := json.NewDecoder(strings.NewReader(string(out)))
	d.Token() // [
	d.Token() // {
	var keys []string
	for d.More() {
		k, _ := d.Token()
		keys = append(keys, k.(string))
		var skip json.RawMessage
		d.Decode(&skip)
	}
	return keys
}
