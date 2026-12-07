package mcpsurface

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

// Register adds the two tools to m, each with the catalog of its functions in its description (the
// action tool only when there are actions). Register after every function is added.
func (s *Surface) Register(m *mcp.Server) {
	g := s.cfg.Global
	mcp.AddTool(m, &mcp.Tool{Name: g, Description: s.describe(s.cfg.CodeIntro, Code),
		InputSchema: S{"type": "object", "required": []string{"code"}, "properties": S{
			"code": S{"type": "string", "minLength": 1, "description": "JavaScript: a function body that returns the result, e.g. " + s.cfg.Example},
		}}},
		func(ctx context.Context, _ *mcp.CallToolRequest, in codeIn) (*mcp.CallToolResult, any, error) {
			return s.withEvents(s.RunProgram(ctx, in.Code)), nil, nil
		})
	if len(s.Names(Act)) == 0 {
		return
	}
	mcp.AddTool(m, &mcp.Tool{Name: g + "_act", Description: s.describe(s.cfg.ActIntro, Act),
		InputSchema: S{"type": "object", "required": []string{"tool"}, "properties": S{
			"tool": S{"type": "string", "description": "The action's name, e.g. " + s.cfg.ActExample + "."},
			"args": S{"type": []string{"object", "null"}, "description": "Its arguments."},
		}}},
		func(ctx context.Context, _ *mcp.CallToolRequest, in actIn) (*mcp.CallToolResult, any, error) {
			return s.withEvents(s.Call(ctx, in.Tool, in.Args)), nil, nil
		})
}

// describe is a tool's description: intro, then one catalog line per function of class c.
func (s *Surface) describe(intro string, c Class) string {
	var b strings.Builder
	b.WriteString(intro)
	for _, n := range s.Names(c) {
		b.WriteString(line(s.tools[n]) + "\n")
	}
	return strings.TrimSpace(b.String())
}

type codeIn struct {
	Code string `json:"code"`
}

type actIn struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

// codeOut is a program's result when something it read is third-party text.
type codeOut struct {
	Result    json.RawMessage `json:"result"`
	Untrusted bool            `json:"untrusted"`
	Note      string          `json:"note"`
}

// env is what a program reaches: the code functions, help for every function, and calls that check
// their arguments first. Each call is noted for Record, and one that returns untrusted text marks the
// whole result untrusted.
func (s *Surface) env(calls *[]Call, mu *sync.Mutex, untrusted *atomic.Bool) codemode.Env {
	return codemode.Env{
		Global: s.cfg.Global,
		Names:  s.Names(Code),
		Lookup: func(name string) error {
			t := s.lookup(name)
			switch {
			case t == nil:
				return s.unknown(name)
			case t.Class != Code:
				return failure(t.Name + ` takes an action: call it with ` + s.cfg.Global + `_act("` + t.Name + `", {...})`)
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
			mu.Lock()
			*calls = append(*calls, Call{Tool: s.cfg.Global + "_" + t.Name, Args: args})
			mu.Unlock()
			res := t.run(context.WithValue(ctx, programKey{}, true), args)
			text := Text(res)
			if res.IsError {
				return "", errors.New(text)
			}
			var m struct {
				Untrusted bool `json:"untrusted"`
			}
			if strings.HasPrefix(text, "{") && json.Unmarshal([]byte(text), &m) == nil && m.Untrusted {
				untrusted.Store(true)
			}
			return text, nil
		},
	}
}

// RunProgram runs one program and returns its result, recorded under Global with the bytes the model
// gets (its calls are recorded on their own, with none).
func (s *Surface) RunProgram(ctx context.Context, code string) (res *mcp.CallToolResult) {
	started := s.cfg.Now()
	var (
		calls     []Call
		mu        sync.Mutex
		untrusted atomic.Bool
	)
	defer func() {
		if r := recover(); r != nil {
			res = s.fail(fmt.Sprintf("Error: %v", r))
		}
		if s.cfg.Record != nil {
			mu.Lock()
			defer mu.Unlock()
			s.cfg.Record(ctx, s.cfg.Global, Program{Calls: calls}, started, s.cfg.Now(), len(Text(res)), res.IsError)
		}
	}()
	if strings.TrimSpace(code) == "" {
		return s.fail("code is empty: send a function body such as " + s.cfg.Example)
	}
	out, err := codemode.Isolated(ctx, s.env(&calls, &mu, &untrusted), s.cfg.Limits, code, s.cfg.Worker)
	if err != nil {
		if untrusted.Load() { // the error may quote what the program read
			return s.fail(err.Error() + "\n\nThe program read third-party text before it failed. " + s.cfg.UntrustedNote)
		}
		return s.fail(err.Error())
	}
	if untrusted.Load() {
		return s.ok(codeOut{Result: out, Untrusted: true, Note: s.cfg.UntrustedNote})
	}
	return s.ok(plain(out))
}

// plain is a program's result as the model reads it: a returned string // digest) as its own text, like a function that returns text, not as a JSON string with every newline
// and quote escaped; anything else as the JSON it is (so hints rewrite errors in it as JSON text).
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
			case float64, bool:
				rec[i] = fmt.Sprint(x)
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
