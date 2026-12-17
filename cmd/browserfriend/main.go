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
	"slices"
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

// commands are the subcommands; with none, browserfriend serves MCP.
var commands = []struct{ name, args, summary string }{
	{"start", "[url...]", "open the browser for you, such as to sign in; it stays open"},
	{"stop", "", "end run's background session, and close the browser browserfriend started"},
	{"run", "[file | - | -e code]", "run a program as your agent would and print its result; the next run goes on in its tabs"},
	{"password", "add <site>", "save a sign-in in the system keychain for your agent to type unseen; also list, remove <site>"},
	{"doctor", "", "check the browser, settings and MCP clients, and say what to fix"},
	{"setup", "[client...]", "add browserfriend to your MCP clients: those it finds, or those named"},
	{"skill", "[install [client...]]", "print the guide for an agent using browserfriend from a shell; install adds the skill that points agents to it"},
	{"version", "", "print the version"},
	{"help", "", "print this"},
}

// options are the flags. home and config are taken before or after a subcommand.
type options struct {
	home, config, eval    string
	dryRun, version, once bool
}

// flagSet is the flags for command ("" for serving): the shared ones, and the command's own.
func flagSet(command string, o *options, stderr io.Writer) *flag.FlagSet {
	flags := flag.NewFlagSet("browserfriend "+command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.home, "home", o.home, "folder for the browser profile and settings.json (default ~/.browserfriend)")
	flags.StringVar(&o.config, "config", o.config, "a project's tool: its global, intro, home and the MCP servers whose tools it adds (see docs/embedding.md)")

	switch command {
	case "":
		flags.BoolVar(&o.version, "version", false, "print the version")
	case "run":
		flags.StringVar(&o.eval, "e", "", "the program itself, instead of a file")
		flags.BoolVar(&o.once, "once", false, "run in a session of its own that ends with the program, closing its tabs, instead of the background session the next run goes on in")
	case "setup", "skill":
		flags.BoolVar(&o.dryRun, "dry-run", false, "show what would change, and change nothing")
	}

	flags.Usage = func() {
		fmt.Fprint(stderr, "Usage:\n  browserfriend [flags]"+strings.Repeat(" ", 22)+"serve MCP on stdin and stdout, for your agent\n")

		for _, c := range commands {
			fmt.Fprintf(stderr, "  %-42s %s\n", strings.TrimSpace("browserfriend "+c.name+" "+c.args), c.summary)
		}

		fmt.Fprint(stderr, "\nFlags:\n")
		flags.PrintDefaults()
	}

	return flags
}

// run serves MCP on stdin and stdout, runs a subcommand, or runs one program as the worker
// (codemode.WorkerCommand).
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == codemode.WorkerCommand {
		if code := codemode.Serve(stdin, stdout, version); code != 0 {
			return exitCode(code)
		}

		return nil
	}

	var o options

	flags := flagSet("", &o, stderr)
	err := flags.Parse(args)
	rest, command := flags.Args(), ""

	if err == nil && len(rest) > 0 {
		command = rest[0]
		if command == "help" {
			flagSet("", &o, stdout).Usage()
			return nil
		}

		if !slices.ContainsFunc(commands, func(c struct{ name, args, summary string }) bool { return c.name == command }) && command != sessionCommand {
			fmt.Fprintf(stderr, "browserfriend: no command %q\n", command)
			flags.Usage()

			return exitCode(2)
		}

		// flags may follow the command too, and go among its words: browserfriend start --home /path
		// https://site.example, browserfriend setup cursor --dry-run
		flags = flagSet(command, &o, stderr)
		rest, err = parseAmong(flags, rest[1:])
	}

	switch {
	case errors.Is(err, flag.ErrHelp):
		return nil
	case err != nil:
		return exitCode(2) // as flag.ExitOnError: Parse printed the error and the usage
	case o.version || command == "version":
		fmt.Fprintln(stdout, "browserfriend", version)
		return nil
	}

	project := projectConfig{Global: "bf"}
	if o.config != "" {
		if err := readConfig(o.config, &project); err != nil {
			return err
		}
	}

	home, err := homeFolder(cmp.Or(o.home, project.Home))
	if err != nil {
		return err
	}

	// The background session is a process of its own, started elsewhere: it gets absolute paths.
	config := o.config
	if config != "" {
		if config, err = filepath.Abs(config); err != nil {
			return err
		}
	}

	if home, err = filepath.Abs(home); err != nil {
		return err
	}

	switch command {
	case "start":
		return browserfriend.StartBrowser(home, rest)
	case "stop":
		if info, ok := readSessionInfo(home); ok {
			if err := stopSession(context.Background(), home, info); err != nil {
				return err
			}
		}

		return browserfriend.CloseBrowser(home)
	case "run":
		return runCommand(home, project, config, o.eval, o.once, rest, stdin, stdout, stderr)
	case sessionCommand:
		return serveSession(home, project, config)
	case "doctor":
		return doctor(home, o.home, stdout)
	case "password":
		return password(rest, stdin, stdout)
	case "setup":
		return setup(o.home, o.config, rest, o.dryRun, stdout)
	case "skill":
		return skill(home, project, o, rest, stdout, stderr)
	}

	// The plugin's launcher passes on SIGTERM and SIGHUP too: each ends the server so its tabs close.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	session, tool, _, err := newTool(ctx, home, project)
	if err != nil {
		return err
	}
	defer session.Close()

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "browserfriend", Version: version}, nil)
	tool.Register(mcpServer)

	return mcpServer.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopCloser{stdout}})
}

// homeFolder is home with ~/ expanded; empty means ~/.browserfriend.
func homeFolder(home string) (string, error) {
	home = cmp.Or(home, "~/.browserfriend")

	rest, ok := strings.CutPrefix(home, "~/")
	if !ok {
		return home, nil
	}

	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(userHome, rest), nil
}

// newTool is the session on home and its tool, with the project's servers added, as an agent gets it.
func newTool(ctx context.Context, home string, project projectConfig) (*browserfriend.Session, *mcptool.Tool, mcptool.Config, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, nil, mcptool.Config{}, err
	}

	if executable, err = filepath.EvalSymlinks(executable); err != nil {
		return nil, nil, mcptool.Config{}, err
	}

	session, err := browserfriend.New(browserfriend.Options{Home: home, Worker: codemode.Command(executable, version)})
	if err != nil {
		return nil, nil, mcptool.Config{}, err
	}

	config := session.Config(project.Global)
	if project.Intro != "" {
		config.Intro = project.Intro + " " + config.Intro
	}

	tool := mcptool.New(config)
	session.AddTo(tool)

	if err := session.Import(ctx, tool, project.Servers); err != nil {
		session.Close()
		return nil, nil, mcptool.Config{}, err
	}

	return session, tool, config, nil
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

// parseAmong parses flags wherever they are among args, and returns the other words in their order.
// After --, every word is one of them.
func parseAmong(flags *flag.FlagSet, args []string) ([]string, error) {
	var words []string

	for len(args) > 0 {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}

		rest := flags.Args()

		// Parse stops at the first word, or just after a --, which it drops.
		if parsed := len(args) - len(rest); parsed > 0 && args[parsed-1] == "--" {
			return append(words, rest...), nil
		}

		if len(rest) == 0 {
			break
		}

		words, args = append(words, rest[0]), rest[1:]
	}

	return words, nil
}
