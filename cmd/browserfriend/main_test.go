package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

// The test binary is the worker too, as the real one is: run starts os.Executable for programs. With
// BF_TEST_MAIN set it is the whole command.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand || os.Getenv("BF_TEST_MAIN") != "" {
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

	inputReader, inputWriter := io.Pipe()
	outputReader, outputWriter := io.Pipe()

	done := make(chan error, 1)
	go func() {
		done <- run([]string{"--home", home}, inputReader, outputWriter, io.Discard)

		outputWriter.Close()
	}()

	client, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), &mcp.IOTransport{Reader: outputReader, Writer: inputWriter}, nil)
	if err != nil {
		t.Fatal(err)
	}

	tools, err := client.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "bf" {
		t.Fatalf("tools: %v %v", tools, err)
	}

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "bf", Arguments: map[string]any{"code": "return bf.settings().guard"}})
	if err != nil || result.IsError || mcpText(result) != "stop" {
		t.Fatalf("program: %v %v %s", result, err, mcpText(result))
	}

	client.Close()

	if err := <-done; err != nil {
		t.Errorf("run after the client left: %v", err)
	}
}

// SIGTERM and SIGHUP, which the plugin's launcher passes on, end the server as Ctrl-C does: run returns,
// so the session closes its tabs, rather than the signal killing the process.
func TestSignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no signals to send on Windows")
	}

	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		cmd := exec.Command(os.Args[0], "--home", t.TempDir())

		cmd.Env = append(os.Environ(), "BF_TEST_MAIN=1")

		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()

		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}

		// Once the client is connected the server is running, its signal handling in place.
		if _, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), &mcp.IOTransport{Reader: stdout, Writer: stdin}, nil); err != nil {
			t.Fatal(err)
		}

		cmd.Process.Signal(signal)

		if cmd.Wait(); cmd.ProcessState.Sys().(syscall.WaitStatus).Signaled() {
			t.Errorf("%v killed the server instead of ending it", signal)
		}
	}
}

func mcpText(result *mcp.CallToolResult) string {
	var builder strings.Builder

	for _, content := range result.Content {
		if textContent, ok := content.(*mcp.TextContent); ok {
			builder.WriteString(textContent.Text)
		}
	}

	return builder.String()
}

// Without --home the settings come from ~/.browserfriend.
func TestDefaultHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	os.Mkdir(filepath.Join(home, ".browserfriend"), 0o700)

	if err := os.WriteFile(filepath.Join(home, ".browserfriend", "settings.json"), []byte(`{"guard": "maybe"}`), 0o600); err != nil {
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

	if err := run([]string{"-h"}, strings.NewReader(""), io.Discard, &stderr); err != nil || !strings.Contains(stderr.String(), "-home") || !strings.Contains(stderr.String(), "start [url...]") {
		t.Errorf("-h: %v\n%s", err, stderr.String())
	}
}

// start opens the home's browser for the person instead of serving, with flags before or after it: here
// the home's settings are refused, so nothing starts. HOME is a temporary folder, so a --home that was
// not read would show as the default home's settings, not as a refusal.
func TestStart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())

	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"browser": {"kind": "no-such-browser"}}`), 0o600)

	for _, args := range [][]string{
		{"--home", home, "start", "https://example.com"},
		{"start", "--home", home, "https://example.com"},
	} {
		if err := run(args, strings.NewReader(""), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "browser.kind is one of") {
			t.Errorf("%q: %v", args, err)
		}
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

// --config makes the project's tool: its global and intro, its home, and the tools of its servers next
// to browserfriend's functions. The server here is a second browserfriend, so its bf tool is app.bf.
func TestConfig(t *testing.T) {
	executable, _ := os.Executable()
	config := filepath.Join(t.TempDir(), "app.json")
	project := map[string]any{
		"global": "app", "intro": "A test project.", "home": t.TempDir(),
		"servers": map[string]any{"other": map[string]any{"command": executable, "args": []string{"--home", t.TempDir()}, "env": map[string]string{"BF_TEST_MAIN": "1"}}},
	}

	data, _ := json.Marshal(project)
	if err := os.WriteFile(config, data, 0o600); err != nil {
		t.Fatal(err)
	}

	inputReader, inputWriter := io.Pipe()
	outputReader, outputWriter := io.Pipe()

	done := make(chan error, 1)
	go func() {
		done <- run([]string{"--config", config}, inputReader, outputWriter, io.Discard)

		outputWriter.Close()
	}()

	client, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), &mcp.IOTransport{Reader: outputReader, Writer: inputWriter}, nil)
	if err != nil {
		t.Fatal(err)
	}

	tools, err := client.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "app" || !strings.HasPrefix(tools.Tools[0].Description, "A test project. ") {
		t.Fatalf("tools: %v %v", tools, err)
	}

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "app", Arguments: map[string]any{"code": `return [app.bf({code: "return 1 + 1"}), app.tabs()]`}})
	if err != nil || result.IsError || mcpText(result) != "[2,[]]" {
		t.Fatalf("program: %v %s", err, mcpText(result))
	}

	client.Close()

	if err := <-done; err != nil {
		t.Errorf("run after the client left: %v", err)
	}
}

// A --config field browserfriend doesn't know is an error, so a typo doesn't pass unnoticed.
func TestConfigUnknownField(t *testing.T) {
	config := filepath.Join(t.TempDir(), "app.json")
	if err := os.WriteFile(config, []byte(`{"globl": "app"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := run([]string{"--config", config}, strings.NewReader(""), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "globl") {
		t.Errorf("run: %v", err)
	}
}
