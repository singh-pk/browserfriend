package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

// The test binary is the worker too, as the real one is: run starts os.Executable for programs.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// --home picks the folder the settings come from, and a program runs in the worker subcommand.
func TestServe(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"guard": "stop"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- run([]string{"--home", home}, inR, outW, io.Discard)
		outW.Close()
	}()

	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "bf" {
		t.Fatalf("tools: %v %v", tools, err)
	}
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "bf", Arguments: map[string]any{"code": "return bf.settings().guard"}})
	if err != nil || res.IsError || mcpText(res) != "stop" {
		t.Fatalf("program: %v %v %s", res, err, mcpText(res))
	}

	cs.Close()
	if err := <-done; err != nil {
		t.Errorf("run after the client left: %v", err)
	}
}

func mcpText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// Without --home the settings come from ~/.browserfriend.
func TestDefaultHome(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	os.Mkdir(filepath.Join(h, ".browserfriend"), 0o700)
	if err := os.WriteFile(filepath.Join(h, ".browserfriend", "settings.json"), []byte(`{"guard": "maybe"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(nil, strings.NewReader(""), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "guard") {
		t.Errorf("run read no ~/.browserfriend/settings.json: %v", err)
	}
}

// A flag it does not know exits 2 with the usage, as flag.ExitOnError did; -h shows the usage and exits 0.
func TestFlags(t *testing.T) {
	var stderr bytes.Buffer
	err := run([]string{"--port", "1"}, strings.NewReader(""), io.Discard, &stderr)
	var code exitCode
	if !errors.As(err, &code) || code.Error() != "exit status 2" || !strings.Contains(stderr.String(), "flag provided but not defined: -port") || !strings.Contains(stderr.String(), "-home") {
		t.Errorf("unknown flag: %v\n%s", err, stderr.String())
	}

	stderr.Reset()
	if err := run([]string{"-h"}, strings.NewReader(""), io.Discard, &stderr); err != nil || !strings.Contains(stderr.String(), "-home") {
		t.Errorf("-h: %v\n%s", err, stderr.String())
	}
}

// The worker subcommand with no program says so and exits 2. It runs in a process of its own: the
// worker caps its process's memory.
func TestWorkerWithoutProgram(t *testing.T) {
	cmd := exec.Command(os.Args[0], codemode.WorkerCommand)
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(out), "no program to run") {
		t.Errorf("worker: %v %s", err, out)
	}
}
