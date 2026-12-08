// Command browserfriend is an MCP server (stdio) that lets an AI agent use a real Chrome like a person.
package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend"
	"github.com/singh-pk/browserfriend/codemode"
	"github.com/singh-pk/browserfriend/mcptool"
)

// version is set at release (-ldflags "-X main.version=v1.2.3").
var version = "dev"

func main() {
	err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)

	var code exitCode
	switch {
	case errors.As(err, &code):
		os.Exit(int(code))
	case err != nil:
		fmt.Fprintln(os.Stderr, "browserfriend:", err)
		os.Exit(1)
	}
}

// exitCode ends the process with that code; whatever failed has already said why.
type exitCode int

func (c exitCode) Error() string { return "exit status " + strconv.Itoa(int(c)) }

// run serves MCP on stdin and stdout, or runs one program as the worker (codemode.WorkerCommand).
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == codemode.WorkerCommand {
		if code := codemode.Serve(stdin, stdout, version); code != 0 {
			return exitCode(code)
		}

		return nil
	}

	flags := flag.NewFlagSet("browserfriend", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprint(stderr, "Usage:\n  browserfriend [flags]                 serve MCP on stdin and stdout\n"+
			"  browserfriend [flags] start [url...]  open the browser for the person, such as to sign in; it stays open\n")
		flags.PrintDefaults()
	}

	home := flags.String("home", "", "folder for the browser profile and settings.json (default ~/.browserfriend)")

	configFile := flags.String("config", "", "a project's tool: its global, intro, home and the MCP servers whose tools it adds (see docs/embedding.md)")
	err := flags.Parse(args)

	start := err == nil && flags.Arg(0) == "start"
	if start { // flags may follow start too: browserfriend start --home /path https://site.example
		err = flags.Parse(flags.Args()[1:])
	}

	switch {
	case errors.Is(err, flag.ErrHelp):
		return nil
	case err != nil:
		return exitCode(2) // as flag.ExitOnError: Parse printed the error and the usage
	}

	project := projectConfig{Global: "bf"}
	if *configFile != "" {
		if err := readConfig(*configFile, &project); err != nil {
			return err
		}
	}

	*home = cmp.Or(*home, project.Home, "~/.browserfriend")
	if rest, ok := strings.CutPrefix(*home, "~/"); ok {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return err
		}

		*home = filepath.Join(userHome, rest)
	}

	if start {
		return browserfriend.StartBrowser(*home, flags.Args())
	}

	executable, err := os.Executable()
	if err != nil {
		return err
	}

	if executable, err = filepath.EvalSymlinks(executable); err != nil {
		return err
	}

	session, err := browserfriend.New(browserfriend.Options{Home: *home, Worker: codemode.Command(executable, version)})
	if err != nil {
		return err
	}
	defer session.Close()

	// The plugin's launcher passes on SIGTERM and SIGHUP too: each ends the server so its tabs close.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	config := session.Config(project.Global)
	if project.Intro != "" {
		config.Intro = project.Intro + " " + config.Intro
	}

	tool := mcptool.New(config)
	session.AddTo(tool)

	if err := session.Import(ctx, tool, project.Servers); err != nil {
		return err
	}

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "browserfriend", Version: version}, nil)
	tool.Register(mcpServer)

	return mcpServer.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopCloser{stdout}})
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

// projectConfig is the --config file: the project's tool, on its own global, with the tools of its MCP
// servers next to browserfriend's functions.
type projectConfig struct {
	Global  string                          `json:"global"`
	Intro   string                          `json:"intro"`
	Home    string                          `json:"home"`
	Servers map[string]browserfriend.Server `json:"servers"`
}

// readConfig reads the --config file into project; a field it doesn't know is an error, so a typo
// doesn't pass unnoticed.
func readConfig(file string, project *projectConfig) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(project); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}

	return nil
}
