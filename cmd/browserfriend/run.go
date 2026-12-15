package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// runCommand runs one program as an agent's would, in a session of its own on home, and prints its
// result to stdout: a returned string as its text, anything else as JSON or CSV, as the agent reads it.
// What the session noticed along the way (a cut instruction, a captcha) goes to stderr. The program
// comes from -e, from a file, or from stdin with -. A failed program prints why and exits 1.
func runCommand(home string, project projectConfig, eval string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	code, err := programSource(eval, args, stdin)
	if err != nil {
		fmt.Fprintln(stderr, "browserfriend run:", err)
		return exitCode(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	session, tool, config, err := newTool(ctx, home, project)
	if err != nil {
		return err
	}
	defer session.Close() // closes the tabs the program opened, as when an agent's session ends

	result := tool.RunProgram(ctx, code)

	if config.Events != nil {
		if events := config.Events(); len(events) > 0 {
			data, _ := json.Marshal(events)
			fmt.Fprintln(stderr, "browserfriend: events:", string(data))
		}
	}

	text := mcpText(result)
	if result.IsError {
		fmt.Fprintln(stderr, "browserfriend run:", text)
		return exitCode(1)
	}

	fmt.Fprintln(stdout, strings.TrimRight(text, "\n"))

	return nil
}

// programSource is the program: eval, or the file named, or stdin when it is "-".
func programSource(eval string, args []string, stdin io.Reader) (string, error) {
	switch {
	case eval != "" && len(args) > 0:
		return "", fmt.Errorf("give the program with -e or as a file, not both")
	case eval != "":
		return eval, nil
	case len(args) != 1:
		return "", fmt.Errorf("give one program: a file, - for stdin, or -e 'return bf.tabs()'")
	case args[0] == "-":
		data, err := io.ReadAll(stdin)
		return string(data), err
	}

	data, err := os.ReadFile(args[0])

	return string(data), err
}

// mcpText is the text of a result's content.
func mcpText(result *mcp.CallToolResult) string {
	var builder strings.Builder

	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			builder.WriteString(text.Text)
		}
	}

	return builder.String()
}
