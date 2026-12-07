package server

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

var update = flag.Bool("update", false, "rewrite testdata/description.golden")

// What the model sees, the tool's description and every function's help, is pinned: a change to it is a
// change to what the model reads, so it must be deliberate (go test -run Description -update).
func TestDescription(t *testing.T) {
	exe, _ := os.Executable()
	s, err := New(Options{Home: t.TempDir(), Worker: codemode.Command(exe, "test")})
	if err != nil {
		t.Fatal(err)
	}
	m := mcp.NewServer(&mcp.Implementation{Name: "browserfriend"}, nil)
	s.Register(m)
	ct, st := mcp.NewInMemoryTransports()
	if _, err := m.Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 {
		t.Fatalf("tools: %v %v", tools, err)
	}
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "bf", Arguments: map[string]any{
		"code": `return ["tabs", "snapshot", "query", "check", "open", "click", "type", "select", "press", "scroll", "back", "wait", "upload", "close", "settings"].map(n => bf.help(n)).join("\n\n")`}})
	if err != nil || res.IsError {
		t.Fatalf("help: %v %v", res, err)
	}
	var help strings.Builder
	for _, c := range res.Content {
		help.WriteString(c.(*mcp.TextContent).Text)
	}
	got := tools.Tools[0].Description + "\n\n" + help.String() + "\n"

	file := filepath.Join("testdata", "description.golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the description changed (go test -run Description -update if meant):\n%s", got)
	}
}
