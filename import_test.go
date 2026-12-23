package browserfriend

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/mcptool"
)

// projectTool is a tool on the global app with browserfriend's functions and those of a project server
// that also serves the tools named in extra, and the session it belongs to.
func projectTool(t *testing.T, extra ...string) (*mcptool.Tool, *Session, error) {
	t.Helper()

	session := newServer(t, t.TempDir())
	t.Cleanup(session.Close)

	tool := mcptool.New(session.Config("app"))
	session.AddTo(tool)

	executable, _ := os.Executable()
	err := session.Import(t.Context(), tool, map[string]Server{"project": {Command: executable, Args: append([]string{"project-server"}, extra...)}})

	return tool, session, err
}

func resultText(result *mcp.CallToolResult) string { return result.Content[0].(*mcp.TextContent).Text }

// A program calls a project server's tool and a browserfriend function together; the tool's
// description is its help, its error the program's error.
func TestImport(t *testing.T) {
	tool, _, err := projectTool(t)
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
		if _, _, err := projectTool(t, name); err == nil || !strings.Contains(err.Error(), "server project") || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An imported call costs little more than a call of browserfriend's own (locally 0.05-0.1 ms): the
// server stays connected, so a call is one more round trip on a pipe. How long that takes depends on the
// machine and on what else it runs, so the limit is in round trips, timed in turn with the calls.
func TestImportedCallCost(t *testing.T) {
	tool, session, err := projectTool(t)
	if err != nil {
		t.Fatal(err)
	}

	const calls = 99

	program := func(call string) func() {
		return func() {
			if result := tool.RunProgram(t.Context(), fmt.Sprintf("for (let i = 0; i < %d; i++) %s; return 1", calls, call)); result.IsError {
				t.Fatal(resultText(result))
			}
		}
	}

	roundTrips := func() {
		for range calls {
			if _, err := session.imported[0].CallTool(t.Context(), &mcp.CallToolParams{Name: "greet", Arguments: map[string]any{"name": "Ada"}}); err != nil {
				t.Fatal(err)
			}
		}
	}

	best := [3]time.Duration{time.Hour, time.Hour, time.Hour}

	for range 5 {
		for i, run := range []func(){program("app.tabs()"), program(`app.greet({name: "Ada"})`), roundTrips} {
			start := time.Now()

			run()

			best[i] = min(best[i], time.Since(start)/calls)
		}
	}

	native, imported, roundTrip := best[0], best[1], best[2]
	t.Logf("per call: browserfriend's %v, imported %v, a round trip %v", native, imported, roundTrip)

	if extra := imported - native; extra > 5*roundTrip {
		t.Errorf("an imported call costs %v more than a native one, over 5 round trips of %v", extra, roundTrip)
	}
}
