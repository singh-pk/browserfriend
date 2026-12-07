package mcpsurface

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
func (s *Surface) Register(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{Name: s.cfg.Global, Description: s.describe(),
		InputSchema: S{"type": "object", "required": []string{"code"}, "properties": S{
			"code": S{"type": "string", "minLength": 1, "description": "JavaScript: a function body that returns the result, e.g. " + s.cfg.Example},
		}}},
		func(ctx context.Context, _ *mcp.CallToolRequest, in codeIn) (*mcp.CallToolResult, any, error) {
			return s.withEvents(s.RunProgram(ctx, in.Code)), nil, nil
		})
}

// describe is the tool's description: the intro, then one catalog line per function.
func (s *Surface) describe() string {
	var b strings.Builder
	b.WriteString(s.cfg.Intro)
	for _, n := range s.names() {
		b.WriteString(line(s.tools[n]) + "\n")
	}
	return strings.TrimSpace(b.String())
}

type codeIn struct {
	Code string `json:"code"`
}

// env is what a program reaches: the functions, their help, and calls that check their arguments
// first.
func (s *Surface) env() codemode.Env {
	return codemode.Env{
		Global: s.cfg.Global,
		Names:  s.names(),
		Lookup: func(name string) error {
			if s.lookup(name) == nil {
				return s.unknown(name)
			}
			return nil
		},
		Help: s.Help,
		Call: func(ctx context.Context, name string, args json.RawMessage) (string, error) {
			t := s.lookup(name)
			args, err := t.check(args, s)
			if err != nil {
				return "", err
			}
			res := t.run(ctx, args)
			if res.IsError {
				return "", errors.New(Text(res))
			}
			return Text(res), nil
		},
	}
}

// RunProgram runs one program and returns its result.
func (s *Surface) RunProgram(ctx context.Context, code string) (res *mcp.CallToolResult) {
	defer func() {
		if r := recover(); r != nil {
			res = s.fail(fmt.Sprintf("Error: %v", r))
		}
	}()
	if strings.TrimSpace(code) == "" {
		return s.fail("code is empty: send a function body such as " + s.cfg.Example)
	}
	out, err := codemode.Isolated(ctx, s.env(), s.cfg.Limits, code, s.cfg.Worker)
	if err != nil {
		return s.fail(err.Error())
	}
	return s.ok(plain(out))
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
		if len(r) != len(keys) {
			return "", false
		}
		rec := make([]string, len(keys))
		for i, k := range keys {
			v, ok := r[k]
			if !ok {
				return "", false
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
				return "", false
			}
		}
		w.Write(rec)
	}
	w.Flush()
	return b.String(), true
}

// orderedKeys are the keys of the first object in the JSON list out, in the order the program wrote them.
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
