package mcpsurface

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// resolve prepares a function's input schema for checking arguments. The schemas are the product's
// own, so one that does not resolve is a programming error, found by any test that registers it.
func resolve(name string, schema S) *jsonschema.Resolved {
	b, err := json.Marshal(schema)
	if err != nil {
		panic(fmt.Sprintf("%s: schema: %v", name, err))
	}
	var sc jsonschema.Schema
	if err := json.Unmarshal(b, &sc); err != nil {
		panic(fmt.Sprintf("%s: schema: %v", name, err))
	}
	r, err := sc.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true})
	if err != nil {
		panic(fmt.Sprintf("%s: schema: %v", name, err))
	}
	return r
}

// check validates args against the function's input schema (required fields, types, enums, ranges)
// and fills in its defaults, as the MCP SDK does for a tool called directly. A failure carries the
// function's help, so the next call can be right.
func (t *tool) check(args json.RawMessage, s *Surface) (json.RawMessage, error) {
	v := map[string]any{}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &v); err != nil {
			return nil, t.invalid(s, "the arguments must be one JSON object")
		}
	}
	var inst any = v
	if err := t.valid.ApplyDefaults(&inst); err != nil {
		return nil, t.invalid(s, err.Error())
	}
	if err := t.valid.Validate(&inst); err != nil {
		return nil, t.invalid(s, err.Error())
	}
	return json.Marshal(inst)
}

func (t *tool) invalid(s *Surface, why string) error {
	why = strings.ReplaceAll(why, "validating root: ", "")
	why = strings.ReplaceAll(why, "validating /properties/", "")
	return failure(fmt.Sprintf("%s: invalid arguments: %s\n\n%s", t.Name, why, s.help(t)))
}
