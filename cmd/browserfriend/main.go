// Command browserfriend is an MCP server (stdio) that lets an AI agent use a real Chrome like a person.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
	"github.com/singh-pk/browserfriend/server"
)

// version is set at release (-ldflags "-X main.version=v1.2.3").
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand {
		os.Exit(codemode.Serve(os.Stdin, os.Stdout, version, os.Exit))
	}
	home := flag.String("home", "", "folder for the browser profile and settings.json (default ~/.browserfriend)")
	flag.Parse()
	if err := run(*home); err != nil {
		fmt.Fprintln(os.Stderr, "browserfriend:", err)
		os.Exit(1)
	}
}

func run(home string) error {
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		home = filepath.Join(h, ".browserfriend")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	s, err := server.New(server.Options{Home: home, Worker: codemode.Command(exe, version),
		OneTool: os.Getenv("BF_EXPERIMENT_ONE_TOOL") == "1", Full: os.Getenv("BF_EXPERIMENT_FULL") == "1"})
	if err != nil {
		return err
	}
	defer s.Close()
	m := mcp.NewServer(&mcp.Implementation{Name: "browserfriend", Version: version}, nil)
	s.Register(m)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return m.Run(ctx, &mcp.StdioTransport{})
}
