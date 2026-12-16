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

// runCommand runs one program as an agent's would and prints its result to stdout: a returned string
// as its text, anything else as JSON or CSV, as the agent reads it. What the session noticed along the
// way (a cut instruction, a captcha) goes to stderr. The program comes from -e, from a file, or from
// stdin with -. A failed program prints why and exits 1.
//
// It runs in the background session (session.go), so the next program goes on in the same tabs; with
// once, in a session of its own that ends with it, closing its tabs.
func runCommand(home string, project projectConfig, config, eval string, once bool, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	code, err := programSource(eval, args, stdin)
	if err != nil {
		fmt.Fprintln(stderr, "browserfriend run:", err)
		return exitCode(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	var response sessionResponse

	if once {
		response, err = runOnce(ctx, home, project, code)
	} else {
		var info sessionInfo
		if info, err = ensureSession(ctx, home, config); err == nil {
			response, err = info.call(ctx, sessionRequest{Code: code})
		}
	}

	if ctx.Err() != nil {
		fmt.Fprintln(stderr, "browserfriend run: interrupted")
		return exitCode(130) // as a shell reports a program ended by Ctrl-C
	}

	if err != nil {
		return err
	}

	if len(response.Events) > 0 {
		fmt.Fprintln(stderr, "browserfriend: events:", string(response.Events))
	}

	if response.Error {
		fmt.Fprintln(stderr, "browserfriend run:", response.Text)
		return exitCode(1)
	}

	fmt.Fprintln(stdout, strings.TrimRight(response.Text, "\n"))

	return nil
}

// runOnce runs code in a session of its own on home, and ends the session: its tabs close, and the
// browser it started, unless something is open for the person.
func runOnce(ctx context.Context, home string, project projectConfig, code string) (sessionResponse, error) {
	session, tool, config, err := newTool(ctx, home, project)
	if err != nil {
		return sessionResponse{}, err
	}
	defer session.Close()

	result := tool.RunProgram(ctx, code)
	response := sessionResponse{Text: mcpText(result), Error: result.IsError}

	tool.Unasked() // no AI app here to ask the person through

	if events := config.Events(); len(events) > 0 {
		response.Events, _ = json.Marshal(events)
	}

	return response, nil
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
