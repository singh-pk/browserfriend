package mcptool

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

// The model sees one tool, its description the intro and then the catalog of the functions by name.
func TestOneTool(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)

	result, err := fixture.client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Tools) != 1 || result.Tools[0].Name != "ex" {
		t.Fatalf("tools %v", result.Tools)
	}

	want := "Run a program.\nFunctions:\n" +
		"fails({how?: said|plain|panic}) — fails\n" +
		"note({text, times?: int}) — repeat a note\n" +
		"page_click({ref, double?: bool}) — click an element\n" +
		"status() — how things are"

	if description := result.Tools[0].Description; description != want {
		t.Errorf("description:\n%s\nwant:\n%s", description, want)
	}
}

// A program combines calls, batch included, with their defaults filled in.
func TestProgramCombines(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)

	out, isErr := fixture.program(t, `const s = ex.status(); return {ok: s.ok, twice: ex.note({text: "ab", times: 2}), once: ex.note({text: "c"}), b: ex.batch([["note", {text: "x"}], ["nope", {}]])}`)
	if isErr || !strings.Contains(out, `"twice":"abab"`) || !strings.Contains(out, `"once":"c"`) || !strings.Contains(out, `{"ok":"x"}`) || !strings.Contains(out, "the functions are") {
		t.Fatalf("%s %v", out, isErr)
	}
}

// A returned string is its own text, a table of rows CSV, anything else JSON; an empty program or one
// that fails is an error.
func TestRunProgram(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)

	for code, want := range map[string]string{
		`return "line one\n\"two\""`:                "line one\n\"two\"",
		`return ex.status()`:                        `{"ok":true}`,
		`return [{id: "a", n: 1}, {id: "b", n: 2}]`: "id,n\na,1\nb,2\n",
	} {
		if out, isErr := fixture.program(t, code); isErr || out != want {
			t.Errorf("%s: %q, %v; want %q", code, out, isErr, want)
		}
	}

	for code, want := range map[string]string{
		"  ":                  "code is empty: send a function body such as return ex.status()",
		"return x":            "ReferenceError: x is not defined (line 1)",
		"return ex.fails({})": "plain (line 1)",
	} {
		if out, isErr := fixture.program(t, code); !isErr || out != want {
			t.Errorf("%q: %q, %v; want the error %q", code, out, isErr, want)
		}
	}
}

// A worker that cannot even be made fails the program, not the server.
func TestRunProgramRecovers(t *testing.T) {
	t.Parallel()
	tool := New(Config{
		Global: "ex", Example: "return 1", Limits: codemode.Limits{Time: time.Second, Calls: 1, Result: 10, Parallel: 1},
		Worker: codemode.Worker{Start: func() *exec.Cmd { return nil }},
	})

	if result := tool.RunProgram(t.Context(), "return 1"); !result.IsError || !strings.HasPrefix(text(result), "internal error: ") {
		t.Errorf("RunProgram = %s", text(result))
	}
}

// Only a list of two or more flat objects with the same keys becomes CSV, its columns in the order the
// program wrote them.
func TestPlain(t *testing.T) {
	t.Parallel()

	for out, want := range map[string]string{
		`"text"`:                                "text",
		`"a\nb"`:                                "a\nb",
		`[{"b":1,"a":"x"},{"b":2.5,"a":"y,z"}]`: "b,a\n1,x\n2.5,\"y,z\"\n",
		`[{"a":null,"b":true},{"a":"","b":false}]`: "a,b\n,true\n,false\n",
		`[{"a":1}]`:               `[{"a":1}]`, // one row
		`[{"a":1},{"b":1}]`:       `[{"a":1},{"b":1}]`,
		`[{"a":1},{"a":1,"b":2}]`: `[{"a":1},{"a":1,"b":2}]`,
		`[{"a":1},{"a":[1]}]`:     `[{"a":1},{"a":[1]}]`, // not flat
		`[{"a":{}},{"a":{}}]`:     `[{"a":{}},{"a":{}}]`,
		`[1,2]`:                   `[1,2]`,
		`[]`:                      `[]`,
		`{"a":1}`:                 `{"a":1}`,
		`null`:                    `null`,
		`1e21`:                    `1e21`,
	} {
		got := plain(json.RawMessage(out))

		text, isString := got.(string)
		if !isString {
			text = string(got.(json.RawMessage))
		}

		if text != want {
			t.Errorf("plain(%s) = %q, want %q", out, text, want)
		}
	}
}

// A saved program runs as a function, shows in the description and in help, and a function's name
// keeps the function.
func TestSavedPrograms(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.tool.config.Programs = func() []Program {
		return []Program{
			{Name: "twice", Description: "notes text twice", Code: `return ex.note({ text: args.text, times: 2 })`},
			{Name: "status", Description: "shadows a function", Code: `return "saved"`},
		}
	}

	if out, isErr := fixture.program(t, `return ex.twice({ text: "ab" })`); isErr || out != "abab" {
		t.Errorf("twice: %q, %v", out, isErr)
	}

	if out, isErr := fixture.program(t, `return ex.status()`); isErr || out != `{"ok":true}` {
		t.Errorf("status: %q, %v", out, isErr)
	}

	if description := fixture.tool.describe(); !strings.Contains(description, "\ntwice(args) — notes text twice") || strings.Contains(description, "shadows") {
		t.Errorf("description: %s", description)
	}

	if help, err := fixture.tool.Help("ex.twice"); err != nil || !strings.Contains(help, "ex.twice(args) — saved program: notes text twice\nreturn ex.note") {
		t.Errorf("help: %q, %v", help, err)
	}
}

// Pictures the functions left come after the program's result, once, and with a failed program's error too.
func TestImages(t *testing.T) {
	t.Parallel()

	var left []Image

	tool := New(Config{
		Global: "ex", Example: "return 1", Worker: testWorker,
		Limits: codemode.Limits{Time: 30 * time.Second, Calls: 20, Result: 4 << 10, Parallel: 2},
		Images: func() []Image {
			images := left
			left = nil

			return images
		},
	})
	Add(tool, Func{Name: "look", Summary: "look", Schema: Object{"type": "object", "properties": Object{}}}, func(context.Context, struct{}) (any, error) {
		left = append(left, Image{Data: []byte("picture"), Type: "image/jpeg"})
		return "looked", nil
	})

	for _, test := range []struct {
		code   string
		images int
		failed bool
	}{{"return ex.look()", 1, false}, {"return 1", 0, false}, {"ex.look(); throw new Error('no')", 1, true}} {
		result := tool.RunProgram(t.Context(), test.code)
		if len(result.Content) != 1+test.images || result.IsError != test.failed {
			t.Fatalf("%s: %d parts, error %v", test.code, len(result.Content), result.IsError)
		}

		if test.images > 0 {
			if image, ok := result.Content[1].(*mcp.ImageContent); !ok || string(image.Data) != "picture" || image.MIMEType != "image/jpeg" {
				t.Errorf("%s: %+v", test.code, result.Content[1])
			}
		}
	}
}
