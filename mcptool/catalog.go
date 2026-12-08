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
	f := t.lookup(name)
	if f == nil {
		return "", t.unknown(name)
	}
	return t.help(f), nil
}

func (t *Tool) help(f *function) string {
	text := t.cfg.Global + "." + f.Name + "(" + signature(f.Schema, true) + ")\n" + f.Description
	if notes := paramNotes(f.Schema, ""); len(notes) > 0 {
		text += "\nParameters:\n" + strings.Join(notes, "\n")
	}
	return text
}

// line is f's catalog line: its compact signature and summary.
func line(f *function) string {
	return f.Name + "(" + signature(f.Schema, false) + ") — " + f.Summary
}

// unknown is the error for a name that is no function, with the closest names.
func (t *Tool) unknown(name string) error {
	near := closest(t.short(name), t.names(), 5)
	if len(near) == 0 {
		return failure(fmt.Sprintf("no function %q: the %s description lists them all", name, t.cfg.Global))
	}
	return failure(fmt.Sprintf("no function %q; close names: %s", name, strings.Join(near, ", ")))
}

// closest are up to n names nearest to name: those containing it, or containing a word of it, first;
// then by edit distance.
func closest(name string, all []string, n int) []string {
	type cand struct {
		name string
		d    int
	}
	var cs []cand
	for _, a := range all {
		d := distance(name, a)
		if strings.Contains(a, name) || strings.Contains(name, a) {
			d = 0
		} else {
			for w := range strings.SplitSeq(name, "_") {
				if len(w) > 2 && strings.Contains(a, w) {
					d = min(d, 2)
				}
			}
		}
		if d <= max(3, len(name)/3) {
			cs = append(cs, cand{a, d})
		}
	}
	slices.SortFunc(cs, func(x, y cand) int { return cmp.Or(x.d-y.d, strings.Compare(x.name, y.name)) })

	var out []string
	for _, c := range cs[:min(n, len(cs))] {
		out = append(out, c.name)
	}
	return out
}

// distance is the Levenshtein distance between a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// signature renders an object schema's properties as {a, b?: int, c?: x|y}: required first in their
// order, then the optional ones by name. Strings have no type. full spells out every enum value and
// nested object; the catalog's compact form shortens long enums and writes nested objects as {...}.
func signature(schema Object, full bool) string {
	props, _ := schema["properties"].(Object)
	if len(props) == 0 {
		return ""
	}
	req := required(schema)
	var opt []string
	for k := range props {
		if !slices.Contains(req, k) {
			opt = append(opt, k)
		}
	}
	slices.Sort(opt)

	parts := make([]string, 0, len(props))
	for _, k := range slices.Concat(req, opt) {
		name := k
		if !slices.Contains(req, k) {
			name += "?"
		}
		p, _ := props[k].(Object)
		if t := typeOf(p, full); t != "" {
			name += ": " + t
		}
		parts = append(parts, name)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// required are the schema's required properties, written in Go ([]string) or decoded from JSON ([]any).
func required(schema Object) []string {
	switch r := schema["required"].(type) {
	case []string:
		return r
	case []any:
		var out []string
		for _, v := range r {
			out = append(out, fmt.Sprint(v))
		}
		return out
	}
	return nil
}

// typeOf renders one property's type: "" for a plain string.
func typeOf(p Object, full bool) string {
	if e, ok := p["enum"].([]string); ok {
		if !full && len(e) > 5 {
			return strings.Join(e[:3], "|") + "|..."
		}
		return strings.Join(e, "|")
	}
	t := p["type"]
	if ts, ok := t.([]string); ok && len(ts) > 0 { // e.g. ["number", "null"]: the first is the type
		t = ts[0]
	}
	switch t {
	case "integer":
		return "int"
	case "number":
		return "number"
	case "boolean":
		return "bool"
	case "array":
		items, _ := p["items"].(Object)
		return "[" + cmp.Or(typeOf(items, full), "string") + "]"
	case "object":
		if _, ok := p["properties"]; ok && full {
			return signature(p, true)
		}
		return "{...}"
	}
	return ""
}

// paramNotes are the parameters' own descriptions, nested ones by their path (a.b, list[].c).
func paramNotes(schema Object, prefix string) []string {
	props, _ := schema["properties"].(Object)
	var out []string
	for _, k := range slices.Sorted(maps.Keys(props)) {
		p, _ := props[k].(Object)
		if d, _ := p["description"].(string); d != "" {
			out = append(out, "- "+prefix+k+": "+d)
		}
		if items, ok := p["items"].(Object); ok && items["type"] == "object" {
			out = append(out, paramNotes(items, prefix+k+"[].")...)
		} else if p["type"] == "object" {
			out = append(out, paramNotes(p, prefix+k+".")...)
		}
	}
	return out
}
