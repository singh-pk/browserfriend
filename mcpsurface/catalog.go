package mcpsurface

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Help is the named function's full help: how to call it with every parameter, its description, and
// the parameters' own descriptions. An unknown name's error names the closest ones.
func (s *Surface) Help(name string) (string, error) {
	t := s.lookup(name)
	if t == nil {
		return "", s.unknown(name)
	}
	return s.help(t), nil
}

func (s *Surface) help(t *tool) string {
	var b strings.Builder
	b.WriteString(s.usage(t, signature(t.Schema, true)) + "\n" + t.Desc)
	if notes := paramNotes(t.Schema, ""); len(notes) > 0 {
		b.WriteString("\nParameters:\n" + strings.Join(notes, "\n"))
	}
	return b.String()
}

// usage is how the model writes a call to t: <global>.<name>({...}) or <global>_act("<name>", {...}).
func (s *Surface) usage(t *tool, args string) string {
	if t.Class == Code {
		return s.cfg.Global + "." + t.Name + "(" + args + ")"
	}
	return s.cfg.Global + `_act("` + t.Name + `", ` + args + ")"
}

// line is t's catalog line: its compact signature and summary.
func line(t *tool) string {
	return t.Name + "(" + signature(t.Schema, false) + ") — " + t.Summary
}

// unknown is the error for a name that is no function, with the closest names.
func (s *Surface) unknown(name string) error {
	var all []string
	for n := range s.tools {
		all = append(all, n)
	}
	near := closest(s.short(name), all, 5)
	if len(near) == 0 {
		return failure(fmt.Sprintf("no function %q: the %s and %s_act descriptions list them all", name, s.cfg.Global, s.cfg.Global))
	}
	return failure(fmt.Sprintf("no function %q; close names: %s", name, strings.Join(near, ", ")))
}

// closest are up to n names nearest to name: those containing it or a word of it first, then by edit
// distance.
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
			for _, w := range strings.Split(name, "_") {
				if len(w) > 2 && strings.Contains(a, w) {
					d = min(d, 2)
				}
			}
		}
		if d <= max(3, len(name)/3) {
			cs = append(cs, cand{a, d})
		}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].d < cs[j].d || cs[i].d == cs[j].d && cs[i].name < cs[j].name })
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
// order, then the optional ones by name. Strings have no type; full spells out every enum value and
// nested object, the catalog's compact form shortens long enums and writes nested objects as {...}.
func signature(schema S, full bool) string {
	props, _ := schema["properties"].(S)
	if len(props) == 0 {
		return ""
	}
	req := required(schema)
	keys := slices.Clone(req)
	var opt []string
	for k := range props {
		if !slices.Contains(req, k) {
			opt = append(opt, k)
		}
	}
	sort.Strings(opt)
	keys = append(keys, opt...)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		p, _ := props[k].(S)
		name := k
		if !slices.Contains(req, k) {
			name += "?"
		}
		if t := typeOf(p, full); t != "" {
			name += ": " + t
		}
		parts = append(parts, name)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func required(schema S) []string {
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
func typeOf(p S, full bool) string {
	if e, ok := p["enum"].([]string); ok {
		if !full && len(e) > 5 {
			return strings.Join(e[:3], "|") + "|..."
		}
		return strings.Join(e, "|")
	}
	t := p["type"]
	if ts, ok := t.([]string); ok && len(ts) > 0 {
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
		items, _ := p["items"].(S)
		it := typeOf(items, full)
		if it == "" {
			it = "string"
		}
		return "[" + it + "]"
	case "object":
		if _, ok := p["properties"]; ok && full {
			return signature(p, true)
		}
		return "{...}"
	}
	return ""
}

// paramNotes are the parameters' own descriptions, nested ones by their path.
func paramNotes(schema S, prefix string) []string {
	props, _ := schema["properties"].(S)
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		p, _ := props[k].(S)
		if d, _ := p["description"].(string); d != "" {
			out = append(out, "- "+prefix+k+": "+d)
		}
		if items, ok := p["items"].(S); ok && items["type"] == "object" {
			out = append(out, paramNotes(items, prefix+k+"[].")...)
		} else if p["type"] == "object" {
			out = append(out, paramNotes(p, prefix+k+".")...)
		}
	}
	return out
}
