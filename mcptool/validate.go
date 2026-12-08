package mcptool

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// resolve prepares a function's input schema for checking arguments. The schemas are the server's
// own, so one that does not resolve is a programming error, found by any test that registers it.
func resolve(name string, schema Object) *jsonschema.Resolved {
	r, err := func() (*jsonschema.Resolved, error) {
		b, err := json.Marshal(schema)
		if err != nil {
			return nil, err
		}
		var sc jsonschema.Schema
		if err := json.Unmarshal(b, &sc); err != nil {
			return nil, err
		}
		return sc.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true})
	}()
	if err != nil {
		panic(fmt.Sprintf("%s: schema: %v", name, err))
	}
	return r
}

// check validates args against f's input schema (required fields, types, enums, ranges) and fills in
// its defaults, as the MCP SDK does for a tool called directly. A failure carries f's help, so the
// next call can be right.
func (t *Tool) check(f *function, args json.RawMessage) (json.RawMessage, error) {
	v := map[string]any{}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &v); err != nil {
			return nil, t.invalid(f, "the arguments must be one JSON object")
		}
	}
	var inst any = v
	if err := f.valid.ApplyDefaults(&inst); err != nil {
		return nil, t.invalid(f, err.Error())
	}
	if err := f.valid.Validate(&inst); err != nil {
		return nil, t.invalid(f, err.Error())
	}
	return json.Marshal(inst)
}

// invalid is the error for arguments f refuses: why, without the validator's paths, then f's help.
func (t *Tool) invalid(f *function, why string) error {
	why = strings.ReplaceAll(why, "validating root: ", "")
	why = strings.ReplaceAll(why, "validating /properties/", "")
	return failure(fmt.Sprintf("%s: invalid arguments: %s\n\n%s", f.Name, why, t.help(f)))
}
