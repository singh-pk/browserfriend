package mcptool

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Help is the named function's full help: how to call it with every parameter, its description, and
// the parameters' own descriptions. An unknown name's error lists the functions.
func (t *Tool) Help(name string) (string, error) {
	function := t.lookup(name)
	if function == nil {
		short := t.short(name)
		for _, program := range t.programs() {
			if program.Name == short {
				return t.config.Global + "." + program.Name + "(args) — saved program: " + program.Description + "\n" + program.Code, nil
			}
		}

		return "", t.unknown(name)
	}

	return t.help(function), nil
}

func (t *Tool) help(function *function) string {
	text := t.config.Global + "." + function.Name + "(" + signature(function.Schema, true) + ")\n" + function.Description

	if notes := parameterNotes(function.Schema); len(notes) > 0 {
		text += "\nParameters:\n" + strings.Join(notes, "\n")
	}

	return text
}

// unknown is the error for a name that is no function. It lists them all: they are few, and the model
// picks the right one at once.
func (t *Tool) unknown(name string) error {
	return fmt.Errorf("no function %q; the functions are: %s", name, strings.Join(t.names(), ", "))
}

// signature renders an object schema's properties as {a, b?: int, c?: x|y}: required first in their
// order, then the optional ones by name. Strings have no type. full spells out every enum value; the
// catalog's compact form shortens long enums.
func signature(schema Object, full bool, skip ...string) string {
	properties, _ := schema["properties"].(Object)
	if len(properties) == 0 {
		return ""
	}

	requiredKeys, _ := schema["required"].([]string)

	var optionalKeys []string

	for key := range properties {
		if !slices.Contains(requiredKeys, key) && !slices.Contains(skip, key) {
			optionalKeys = append(optionalKeys, key)
		}
	}

	slices.Sort(optionalKeys)

	if len(requiredKeys)+len(optionalKeys) == 0 {
		return ""
	}

	parts := make([]string, 0, len(properties))

	for _, key := range slices.Concat(requiredKeys, optionalKeys) {
		name := key
		if !slices.Contains(requiredKeys, key) {
			name += "?"
		}

		property, _ := properties[key].(Object)
		if typeName := typeOf(property, full); typeName != "" {
			name += ": " + typeName
		}

		parts = append(parts, name)
	}

	return "{" + strings.Join(parts, ", ") + "}"
}

// typeOf renders one property's type: "" for a plain string.
func typeOf(property Object, full bool) string {
	if enum, ok := property["enum"].([]string); ok {
		if !full && len(enum) > 5 {
			return strings.Join(enum[:3], "|") + "|..."
		}

		return strings.Join(enum, "|")
	}

	switch property["type"] {
	case "integer":
		return "int"
	case "number":
		return "number"
	case "boolean":
		return "bool"
	case "array":
		items, _ := property["items"].(Object)

		return "[" + cmp.Or(typeOf(items, full), "string") + "]"
	}

	return ""
}

// parameterNotes are the parameters' own descriptions, by name.
func parameterNotes(schema Object) []string {
	properties, _ := schema["properties"].(Object)

	var notes []string

	for _, key := range slices.Sorted(maps.Keys(properties)) {
		property, _ := properties[key].(Object)
		if description, _ := property["description"].(string); description != "" {
			notes = append(notes, "- "+key+": "+description)
		}
	}

	return notes
}

// Reference is the tool's description as the model sees it, then every function's full help: all of
// it at once, for an agent that reads it ahead of time, such as from a skill.
func (t *Tool) Reference() string {
	var builder strings.Builder

	builder.WriteString(t.describe())

	for _, name := range t.names() {
		builder.WriteString("\n\n" + t.help(t.functions[name]))
	}

	return builder.String()
}
