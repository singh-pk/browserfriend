package mcptool

import (
	"strings"
	"testing"
)

// Help spells out the call with every parameter, the description, and the parameters' notes; the
// global before the name is optional.
func TestHelp(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)

	for name, want := range map[string]string{
		"note":       "ex.note({text, times?: int})\nRepeats text.\nParameters:\n- text: What to repeat.",
		"ex.note":    "ex.note({text, times?: int})\nRepeats text.\nParameters:\n- text: What to repeat.",
		"status":     "ex.status()\nThe status.",
		"page_click": "ex.page_click({ref, opts?: {double?: bool}})\nClicks.\nParameters:\n- opts.double: Twice.",
	} {
		if help, err := fixture.tool.Help(name); err != nil || help != want {
			t.Errorf("Help(%s) = %q, %v; want %q", name, help, err, want)
		}
	}
}

// An unknown name gets the closest names, in a program, from Help or called directly, or the advice
// to read the catalog when none is close.
func TestUnknownName(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	if out, isErr := fixture.program(t, `return ex.notes({text: "a"})`); !isErr || !strings.Contains(out, `no function "notes"; close names: note`) {
		t.Errorf("near miss: %s", out)
	}

	if out, isErr := fixture.program(t, `return ex.zzzzzzzzzz()`); !isErr || !strings.Contains(out, "the ex description lists them all") {
		t.Errorf("far miss: %s", out)
	}

	if _, err := fixture.tool.Help("ex.page_clik"); err == nil || err.Error() != `no function "ex.page_clik"; close names: page_click` {
		t.Errorf("Help of an unknown name: %v", err)
	}

	if result := fixture.tool.call(t.Context(), "stats", nil); !result.IsError || !strings.Contains(Text(result), "close names: status") {
		t.Errorf("direct call of an unknown name: %s", Text(result))
	}
}

func TestClosest(t *testing.T) {
	t.Parallel()
	all := []string{"ledger_query", "queue_list", "page_click", "page_type", "status"}

	for name, want := range map[string]string{
		"ledger":     "ledger_query",         // contained
		"page_clik":  "page_click,page_type", // a word of it, then by distance and name
		"stat":       "status",
		"statuses":   "status", // containing
		"queue_lst":  "queue_list",
		"xyzzy_frob": "",
	} {
		if got := strings.Join(closest(name, all, 2), ","); got != want {
			t.Errorf("closest(%s) = %s, want %s", name, got, want)
		}
	}
}

func TestDistance(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		from, to string
		want     int
	}{{"", "", 0}, {"", "abc", 3}, {"abc", "", 3}, {"kitten", "sitting", 3}, {"note", "notes", 1}, {"same", "same", 0}} {
		if got := distance(test.from, test.to); got != test.want {
			t.Errorf("distance(%q, %q) = %d, want %d", test.from, test.to, got, test.want)
		}
	}
}

// The catalog's signature is compact; help's spells out every enum value and nested object.
func TestSignature(t *testing.T) {
	t.Parallel()
	schema := Object{"type": "object", "required": []any{"b", "a"}, "properties": Object{
		"a": Object{"type": "string"}, "b": Object{"type": "integer"}, "c": Object{"type": "string", "enum": []string{"1", "2", "3", "4", "5", "6"}},
		"d": Object{"type": []string{"number", "null"}}, "e": Object{"type": "array", "items": Object{"type": "object", "properties": Object{"x": Object{"type": "boolean"}}}},
		"f": Object{"type": "array", "items": Object{}}, "g": Object{"enum": []string{"x", "y"}}, "h": Object{"type": "object"},
	}}

	for full, want := range map[bool]string{
		false: "{b: int, a, c?: 1|2|3|..., d?: number, e?: [{...}], f?: [string], g?: x|y, h?: {...}}",
		true:  "{b: int, a, c?: 1|2|3|4|5|6, d?: number, e?: [{x?: bool}], f?: [string], g?: x|y, h?: {...}}",
	} {
		if got := signature(schema, full); got != want {
			t.Errorf("signature(full %v) = %s, want %s", full, got, want)
		}
	}

	if signature(Object{"type": "object"}, true) != "" {
		t.Error("no properties")
	}
}

// Parameter notes cover nested objects and the objects in lists, by their path, sorted.
func TestParameterNotes(t *testing.T) {
	t.Parallel()
	schema := Object{"type": "object", "properties": Object{
		"z":    Object{"type": "string", "description": "Last."},
		"rows": Object{"type": "array", "description": "Rows.", "items": Object{"type": "object", "properties": Object{"id": Object{"type": "string", "description": "Row id."}}}},
		"opts": Object{"type": "object", "properties": Object{"deep": Object{"type": "object", "properties": Object{"on": Object{"type": "boolean", "description": "On."}}}}},
		"tags": Object{"type": "array", "items": Object{"type": "string", "description": "not a parameter"}},
		"bare": Object{"type": "string"},
	}}

	want := "- opts.deep.on: On.\n- rows: Rows.\n- rows[].id: Row id.\n- z: Last."
	if got := strings.Join(parameterNotes(schema, ""), "\n"); got != want {
		t.Errorf("parameterNotes:\n%s\nwant:\n%s", got, want)
	}
}

// Required names come as []string from Go and []any from decoded JSON.
func TestRequired(t *testing.T) {
	t.Parallel()
	for _, schema := range []Object{{"required": []string{"a", "b"}}, {"required": []any{"a", "b"}}} {
		if got := strings.Join(required(schema), ","); got != "a,b" {
			t.Errorf("required(%v) = %s", schema, got)
		}
	}

	if required(Object{}) != nil {
		t.Error("required of none")
	}
}
