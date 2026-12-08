package mcptool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Arguments are checked against the schema before the handler runs; a refusal says why and carries
// the function's help, so the next call can be right.
func TestArgumentsChecked(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)

	for code, why := range map[string]string{
		`return ex.note({times: 0})`:              "note: invalid arguments: ",
		`return ex.note({text: 1})`:               "note: invalid arguments: ",
		`return ex.note({text: "a", times: 1.5})`: "note: invalid arguments: ",
		`return ex.fails({how: "loud"})`:          "fails: invalid arguments: ",
	} {
		out, isErr := fixture.program(t, code)
		if !isErr || !strings.HasPrefix(out, why) || strings.Contains(out, "validating ") {
			t.Errorf("%s: %s", code, out)
		}
	}

	out, isErr := fixture.program(t, `return ex.note({times: 0})`)
	if !isErr || !strings.Contains(out, "\n\nex.note({text, times?: int})\nRepeats text.") || !strings.Contains(out, "- text: What to repeat.") {
		t.Errorf("refusal without the help: %s", out)
	}

	if out, isErr := fixture.program(t, `return ex.page_click()`); !isErr || !strings.Contains(out, `ex.page_click({ref, opts?: {double?: bool}})`) || !strings.Contains(out, "- opts.double: Twice.") {
		t.Errorf("click without arguments: %s", out)
	}

	if out, isErr := fixture.program(t, `return ex.page_click({ref: "e1"})`); isErr || out != "clicked e1" {
		t.Errorf("click: %s", out)
	}
}

// check fills in defaults and refuses anything but one JSON object.
func TestCheck(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	note := fixture.tool.functions["note"]

	for args, want := range map[string]string{
		`{"text":"a"}`:           `{"text":"a","times":1}`,
		`{"text":"a","times":3}`: `{"text":"a","times":3}`,
	} {
		if got, err := fixture.tool.check(note, json.RawMessage(args)); err != nil || string(got) != want {
			t.Errorf("check(%s) = %s, %v; want %s", args, got, err, want)
		}
	}

	for _, args := range []string{`[1]`, `"text"`, `3`, `{`} {
		if _, err := fixture.tool.check(note, json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "the arguments must be one JSON object") {
			t.Errorf("check(%s) = %v", args, err)
		}
	}

	for _, args := range []string{``, `null`, `{}`} {
		if _, err := fixture.tool.check(note, json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "text") {
			t.Errorf("check(%q) without the required text: %v", args, err)
		}
	}

	if got, err := fixture.tool.check(fixture.tool.functions["status"], nil); err != nil || string(got) != `{}` {
		t.Errorf("check of no arguments where none are needed = %s, %v", got, err)
	}
}

// A schema that does not resolve is found when its function is added.
func TestBadSchemaPanics(t *testing.T) {
	t.Parallel()
	tool := newFixture(t).tool
	none := func(context.Context, struct{}) (any, error) { return nil, nil }

	for name, schema := range map[string]Object{
		"a_type_not_a_name": {"type": 3},
		"a_bad_default":     {"type": "object", "properties": Object{"n": Object{"type": "integer", "default": "x"}}},
		"not_json":          {"type": "object", "x": func() {}},
	} {
		panics(t, name, func() { Add(tool, Func{Name: name, Schema: schema}, none) })
	}
}
