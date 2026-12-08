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
	resolved, err := func() (*jsonschema.Resolved, error) {
		encoded, err := json.Marshal(schema)
		if err != nil {
			return nil, err
		}

		var parsed jsonschema.Schema
		if err := json.Unmarshal(encoded, &parsed); err != nil {
			return nil, err
		}

		return parsed.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true})
	}()
	if err != nil {
		panic(fmt.Sprintf("%s: schema: %v", name, err))
	}

	return resolved
}

// check validates args against function's input schema (required fields, types, enums, ranges) and
// fills in its defaults, as the MCP SDK does for a tool called directly. A failure carries function's
// help, so the next call can be right.
func (t *Tool) check(function *function, args json.RawMessage) (json.RawMessage, error) {
	object := map[string]any{}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &object); err != nil {
			return nil, t.invalid(function, "the arguments must be one JSON object")
		}
	}

	var instance any = object
	if err := function.resolved.ApplyDefaults(&instance); err != nil {
		return nil, t.invalid(function, err.Error())
	}

	if err := function.resolved.Validate(&instance); err != nil {
		return nil, t.invalid(function, err.Error())
	}

	return json.Marshal(instance)
}

// invalid is the error for arguments function refuses: why, without the validator's paths, then
// function's help.
func (t *Tool) invalid(function *function, why string) error {
	why = strings.ReplaceAll(why, "validating root: ", "")
	why = strings.ReplaceAll(why, "validating /properties/", "")
	return failure(fmt.Sprintf("%s: invalid arguments: %s\n\n%s", function.Name, why, t.help(function)))
}
