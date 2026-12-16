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
		"page_click": "ex.page_click({ref, double?: bool})\nClicks.\nParameters:\n- double: Twice.",
	} {
		if help, err := fixture.tool.Help(name); err != nil || help != want {
			t.Errorf("Help(%s) = %q, %v; want %q", name, help, err, want)
		}
	}
}

// An unknown name gets the list of functions, in a program, from Help or called directly.
func TestUnknownName(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	want := `no function "notes"; the functions are: fails, note, page_click, status`

	if out, isErr := fixture.program(t, `return ex.notes({text: "a"})`); !isErr || !strings.Contains(out, want) {
		t.Errorf("in a program: %s", out)
	}

	if _, err := fixture.tool.Help("notes"); err == nil || err.Error() != want {
		t.Errorf("Help: %v", err)
	}

	if result := fixture.tool.call(t.Context(), "notes", nil); !result.IsError || text(result) != want {
		t.Errorf("called directly: %s", text(result))
	}
}

// The catalog's signature is compact; help's spells out every enum value.
func TestSignature(t *testing.T) {
	t.Parallel()

	schema := Object{"type": "object", "required": []string{"b", "a"}, "properties": Object{
		"a": Object{"type": "string"}, "b": Object{"type": "integer"}, "c": Object{"type": "string", "enum": []string{"1", "2", "3", "4", "5", "6"}},
		"d": Object{"type": "number"}, "e": Object{"type": "array", "items": Object{"type": "boolean"}},
		"f": Object{"type": "array", "items": Object{}}, "g": Object{"enum": []string{"x", "y"}},
	}}

	for full, want := range map[bool]string{
		false: "{b: int, a, c?: 1|2|3|..., d?: number, e?: [bool], f?: [string], g?: x|y}",
		true:  "{b: int, a, c?: 1|2|3|4|5|6, d?: number, e?: [bool], f?: [string], g?: x|y}",
	} {
		if got := signature(schema, full); got != want {
			t.Errorf("signature(full %v) = %s, want %s", full, got, want)
		}
	}

	if signature(Object{"type": "object"}, true) != "" {
		t.Error("no properties")
	}
}

// Parameter notes are the parameters with a description, sorted by name.
func TestParameterNotes(t *testing.T) {
	t.Parallel()

	schema := Object{"type": "object", "properties": Object{
		"z":    Object{"type": "string", "description": "Last."},
		"rows": Object{"type": "array", "description": "Rows."},
		"bare": Object{"type": "string"},
	}}

	if got := strings.Join(parameterNotes(schema), "\n"); got != "- rows: Rows.\n- z: Last." {
		t.Errorf("parameterNotes = %q", got)
	}
}

// Reference is the description, then each function's full help.
func TestReference(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	reference := fixture.tool.Reference()

	if !strings.HasPrefix(reference, fixture.tool.describe()+"\n\n") {
		t.Errorf("doesn't start with the description:\n%s", reference)
	}

	for _, name := range fixture.tool.names() {
		if help, _ := fixture.tool.Help(name); !strings.Contains(reference, "\n\n"+help) {
			t.Errorf("leaves out %s's help:\n%s", name, reference)
		}
	}
}
