package browserfriend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A saved program is a file in the home's programs folder that later programs call by name, in this
// session and the next, whose description lists it. Empty code deletes it.
func TestSavedPrograms(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	server := newServer(t, home)
	first := &session{t, connect(t, server), server}

	first.function("save", map[string]any{"name": "double", "description": "doubles args.n", "code": "return args.n * 2"}, false)

	file := filepath.Join(home, "programs", "double.js")
	if data, err := os.ReadFile(file); err != nil || string(data) != "// doubles args.n\nreturn args.n * 2\n" {
		t.Fatalf("file: %q, %v", data, err)
	}

	if out := first.code("return bf.double({ n: 21 })", false); out != "42" {
		t.Errorf("same session: %s", out)
	}

	for _, refused := range []map[string]any{
		{"name": "snapshot", "description": "x", "code": "return 1"},
		{"name": "Bad-Name", "description": "x", "code": "return 1"},
		{"name": "nodesc", "code": "return 1"},
	} {
		first.function("save", refused, true)
	}

	// A person can add a program by hand; a file that is no program's name is not one.
	os.WriteFile(filepath.Join(home, "programs", "hello.js"), []byte("return 'hi ' + args.who\n"), 0o600)
	os.WriteFile(filepath.Join(home, "programs", "Not-A-Name.js"), []byte("return 1\n"), 0o600)

	later := newServer(t, home)
	next := &session{t, connect(t, later), later}

	tools, err := next.client.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}

	if description := tools.Tools[0].Description; !strings.Contains(description, "\ndouble(args) — doubles args.n") || !strings.Contains(description, "\nhello(args) — no description: see its help") || strings.Contains(description, "Not-A-Name") {
		t.Errorf("description: %s", description)
	}

	if out := next.code("return [await bf.double({ n: 2 }), await bf.hello({ who: 'Ada' })]", false); out != `[4,"hi Ada"]` {
		t.Errorf("next session: %s", out)
	}

	next.function("save", map[string]any{"name": "double", "code": ""}, false)

	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("deleted program still there: %v", err)
	}
}
