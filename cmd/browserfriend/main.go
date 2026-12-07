// Command browserfriend is an MCP server (stdio) that lets an AI agent use a real Chrome like a person.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
	"github.com/singh-pk/browserfriend/internal/server"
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
		if code := codemode.Serve(stdin, stdout, version, os.Exit); code != 0 {
			return exitCode(code)
		}
		return nil
	}

	fs := flag.NewFlagSet("browserfriend", flag.ContinueOnError)
	fs.SetOutput(stderr)
	home := fs.String("home", "", "folder for the browser profile and settings.json (default ~/.browserfriend)")
	switch err := fs.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return nil
	case err != nil:
		return exitCode(2) // as flag.ExitOnError: Parse printed the error and the usage
	}

	if *home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		*home = filepath.Join(h, ".browserfriend")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	s, err := server.New(server.Options{Home: *home, Worker: codemode.Command(exe, version)})
	if err != nil {
		return err
	}
	defer s.Close()

	m := mcp.NewServer(&mcp.Implementation{Name: "browserfriend", Version: version}, nil)
	s.Register(m)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return m.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopCloser{stdout}})
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }
