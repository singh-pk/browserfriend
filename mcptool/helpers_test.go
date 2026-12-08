package mcptool

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

const testVersion = "test"

// TestMain lets the test binary serve as the codemode worker the tool runs programs in.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand {
		os.Exit(codemode.Serve(os.Stdin, os.Stdout, testVersion, os.Exit))
	}

	os.Exit(m.Run())
}

var testWorker = func() codemode.Worker {
	executable, err := os.Executable()
	if err != nil {
		panic(err)
	}

	return codemode.Command(executable, testVersion)
}()

// fixture is a Tool "ex" with a few functions, registered on an MCP server a client is connected to,
// and the events it reports.
type fixture struct {
	tool   *Tool
	client *mcp.ClientSession
	mutex  sync.Mutex
	events []any
}

type noteInput struct {
	Text  string `json:"text"`
	Times int    `json:"times"`
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	fixture := &fixture{}
	fixture.tool = New(Config{
		Global: "ex", Intro: "Run a program.\nFunctions:\n", Example: "return ex.status()",
		Limits: codemode.Limits{Time: 30 * time.Second, Calls: 20, Result: 4 << 10, Parallel: 2},
		Worker: testWorker,
		Events: func() []any {
			fixture.mutex.Lock()
			defer fixture.mutex.Unlock()
			events := fixture.events
			fixture.events = nil
			return events
		},
	})

	Add(fixture.tool, Func{Name: "status", Summary: "how things are", Description: "The status.", Schema: Object{"type": "object", "properties": Object{}}},
		func(context.Context, struct{}) (any, error) { return map[string]any{"ok": true}, nil })
	Add(fixture.tool, Func{Name: "note", Summary: "repeat a note", Description: "Repeats text.", Schema: Object{"type": "object", "required": []string{"text"}, "properties": Object{
		"text":  Object{"type": "string", "description": "What to repeat."},
		"times": Object{"type": "integer", "minimum": 1, "default": 1},
	}}}, func(_ context.Context, in noteInput) (any, error) { return strings.Repeat(in.Text, in.Times), nil })
	Add(fixture.tool, Func{Name: "fails", Summary: "fails", Description: "Fails.", Schema: Object{"type": "object", "properties": Object{"how": Object{"type": "string", "enum": []string{"said", "plain", "panic"}}}}},
		func(_ context.Context, in struct {
			How string `json:"how"`
		},
		) (any, error) {
			switch in.How {
			case "said":
				return nil, Shown("said plainly")
			case "panic":
				panic("boom")
			}
			return nil, errors.New("plain")
		})
	Add(fixture.tool, Func{Name: "page_click", Summary: "click an element", Description: "Clicks.", Schema: Object{"type": "object", "required": []string{"ref"}, "properties": Object{
		"ref": Object{"type": "string"}, "opts": Object{"type": "object", "properties": Object{"double": Object{"type": "boolean", "description": "Twice."}}},
	}}}, func(_ context.Context, in struct {
		Ref  string `json:"ref"`
		Opts struct {
			Double bool `json:"double"`
		} `json:"opts"`
	},
	) (any, error) {
		return "clicked " + in.Ref, nil
	})

	server := mcp.NewServer(&mcp.Implementation{Name: "ex", Version: testVersion}, nil)
	fixture.tool.Register(server)

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	session, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })

	fixture.client, err = mcp.NewClient(&mcp.Implementation{Name: "client"}, nil).Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fixture.client.Close() })

	return fixture
}

// program runs code through the MCP tool and returns every text of its result, and whether it failed.
func (f *fixture) program(t *testing.T, code string) (string, bool) {
	t.Helper()
	result, err := f.client.CallTool(t.Context(), &mcp.CallToolParams{Name: "ex", Arguments: map[string]any{"code": code}})
	if err != nil {
		t.Fatal(err)
	}

	var texts []string
	for _, content := range result.Content {
		texts = append(texts, content.(*mcp.TextContent).Text)
	}

	return strings.Join(texts, "\n"), result.IsError
}
