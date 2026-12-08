package mcptool

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Help is the named function's full help: how to call it with every parameter, its description, and
// the parameters' own descriptions. An unknown name's error names the closest ones.
func (t *Tool) Help(name string) (string, error) {
	function := t.lookup(name)
	if function == nil {
		return "", t.unknown(name)
	}

	return t.help(function), nil
}

func (t *Tool) help(function *function) string {
	text := t.config.Global + "." + function.Name + "(" + signature(function.Schema, true) + ")\n" + function.Description
	if notes := parameterNotes(function.Schema, ""); len(notes) > 0 {
		text += "\nParameters:\n" + strings.Join(notes, "\n")
	}

	return text
}

// line is function's catalog line: its compact signature and summary.
func line(function *function) string {
	return function.Name + "(" + signature(function.Schema, false) + ") — " + function.Summary
}

// unknown is the error for a name that is no function, with the closest names.
func (t *Tool) unknown(name string) error {
	near := closest(t.short(name), t.names(), 5)
	if len(near) == 0 {
		return failure(fmt.Sprintf("no function %q: the %s description lists them all", name, t.config.Global))
	}

	return failure(fmt.Sprintf("no function %q; close names: %s", name, strings.Join(near, ", ")))
}

// closest are up to limit names nearest to name: those containing it, or containing a word of it,
// first; then by edit distance.
func closest(name string, all []string, limit int) []string {
	type candidate struct {
		name     string
		distance int
	}

	var candidates []candidate
	for _, other := range all {
		edits := distance(name, other)
		if strings.Contains(other, name) || strings.Contains(name, other) {
			edits = 0
		} else {
			for word := range strings.SplitSeq(name, "_") {
				if len(word) > 2 && strings.Contains(other, word) {
					edits = min(edits, 2)
				}
			}
		}

		if edits <= max(3, len(name)/3) {
			candidates = append(candidates, candidate{other, edits})
		}
	}
	slices.SortFunc(candidates, func(first, second candidate) int {
		return cmp.Or(first.distance-second.distance, strings.Compare(first.name, second.name))
	})

	var out []string
	for _, chosen := range candidates[:min(limit, len(candidates))] {
		out = append(out, chosen.name)
	}

	return out
}

// distance is the Levenshtein distance between from and to.
func distance(from, to string) int {
	previous := make([]int, len(to)+1)
	for j := range previous {
		previous[j] = j
	}

	for i := 1; i <= len(from); i++ {
		current := make([]int, len(to)+1)
		current[0] = i
		for j := 1; j <= len(to); j++ {
			cost := 1
			if from[i-1] == to[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous = current
	}

	return previous[len(to)]
}

// signature renders an object schema's properties as {a, b?: int, c?: x|y}: required first in their
// order, then the optional ones by name. Strings have no type. full spells out every enum value and
// nested object; the catalog's compact form shortens long enums and writes nested objects as {...}.
func signature(schema Object, full bool) string {
	properties, _ := schema["properties"].(Object)
	if len(properties) == 0 {
		return ""
	}

	requiredKeys := required(schema)
	var optionalKeys []string
	for key := range properties {
		if !slices.Contains(requiredKeys, key) {
			optionalKeys = append(optionalKeys, key)
		}
	}
	slices.Sort(optionalKeys)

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

// required are the schema's required properties, written in Go ([]string) or decoded from JSON ([]any).
func required(schema Object) []string {
	switch list := schema["required"].(type) {
	case []string:
		return list
	case []any:
		var out []string
		for _, value := range list {
			out = append(out, fmt.Sprint(value))
		}
		return out
	}

	return nil
}

// typeOf renders one property's type: "" for a plain string.
func typeOf(property Object, full bool) string {
	if enum, ok := property["enum"].([]string); ok {
		if !full && len(enum) > 5 {
			return strings.Join(enum[:3], "|") + "|..."
		}
		return strings.Join(enum, "|")
	}

	kind := property["type"]
	if kinds, ok := kind.([]string); ok && len(kinds) > 0 { // e.g. ["number", "null"]: the first is the type
		kind = kinds[0]
	}

	switch kind {
	case "integer":
		return "int"
	case "number":
		return "number"
	case "boolean":
		return "bool"
	case "array":
		items, _ := property["items"].(Object)
		return "[" + cmp.Or(typeOf(items, full), "string") + "]"
	case "object":
		if _, ok := property["properties"]; ok && full {
			return signature(property, true)
		}
		return "{...}"
	}

	return ""
}

// parameterNotes are the parameters' own descriptions, nested ones by their path (a.b, list[].c).
func parameterNotes(schema Object, prefix string) []string {
	properties, _ := schema["properties"].(Object)
	var out []string
	for _, key := range slices.Sorted(maps.Keys(properties)) {
		property, _ := properties[key].(Object)
		if description, _ := property["description"].(string); description != "" {
			out = append(out, "- "+prefix+key+": "+description)
		}

		if items, ok := property["items"].(Object); ok && items["type"] == "object" {
			out = append(out, parameterNotes(items, prefix+key+"[].")...)
		} else if property["type"] == "object" {
			out = append(out, parameterNotes(property, prefix+key+".")...)
		}
	}

	return out
}
