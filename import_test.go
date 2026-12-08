package browserfriend

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/mcptool"
)

// projectTool is a tool on the global app with browserfriend's functions and those of a project server
// that also serves the tools named in extra.
func projectTool(t *testing.T, extra ...string) (*mcptool.Tool, error) {
	t.Helper()

	session := newServer(t, t.TempDir())
	t.Cleanup(session.Close)

	tool := mcptool.New(session.Config("app"))
	session.AddTo(tool)

	executable, _ := os.Executable()
	err := session.Import(t.Context(), tool, map[string]Server{"project": {Command: executable, Args: append([]string{"project-server"}, extra...)}})

	return tool, err
}

func resultText(result *mcp.CallToolResult) string { return result.Content[0].(*mcp.TextContent).Text }

// A program calls a project server's tool and a browserfriend function together; the tool's
// description is its help, its error the program's error.
func TestImport(t *testing.T) {
	tool, err := projectTool(t)
	if err != nil {
		t.Fatal(err)
	}

	if result := tool.RunProgram(t.Context(), `return [app.greet({name: "Ada"}).hello, app.tabs()]`); result.IsError || resultText(result) != `["Ada",[]]` {
		t.Errorf("program: %s", resultText(result))
	}

	if result := tool.RunProgram(t.Context(), `return app.greet({name: ""})`); !result.IsError || !strings.Contains(resultText(result), "say whom to greet") {
		t.Errorf("a failing call: %s", resultText(result))
	}

	if help, err := tool.Help("greet"); err != nil || !strings.Contains(help, "The name is required.") {
		t.Errorf("help %q %v", help, err)
	}
}

// A tool whose name is taken, or is not a function name, stops the import with the reason.
func TestImportRefusesNames(t *testing.T) {
	for _, name := range []string{"open", "Bad-Name"} {
		if _, err := projectTool(t, name); err == nil || !strings.Contains(err.Error(), "server project") || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An imported call costs little more than a call of browserfriend's own (locally 0.05-0.1 ms): the
// server stays connected, so a call is one more round trip on a pipe.
func TestImportedCallCost(t *testing.T) {
	tool, err := projectTool(t)
	if err != nil {
		t.Fatal(err)
	}

	perCall := func(call string) time.Duration {
		best := time.Hour

		for range 5 {
			start := time.Now()

			if result := tool.RunProgram(t.Context(), "for (let i = 0; i < 99; i++) "+call+"; return 1"); result.IsError {
				t.Fatal(resultText(result))
			}

			best = min(best, time.Since(start))
		}

		return best / 99
	}

	native, imported := perCall("app.tabs()"), perCall(`app.greet({name: "Ada"})`)
	t.Logf("per call: browserfriend's %v, imported %v", native, imported)

	if extra := imported - native; extra > max(time.Millisecond, native) { // a slow runner (Windows, -race) makes every call slower
		t.Errorf("an imported call costs %v more than a native one", extra)
	}
}
