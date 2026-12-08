package browserfriend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/mcptool"
)

// Server is a project's MCP server, given as an MCP client's mcpServers entry gives it. Its tools become
// functions of the project's tool (see Session.Import), so it can be written in any language.
type Server struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// Import starts each server and adds its tools to tool as functions, so one program calls them next to
// browserfriend's own. A tool's description is the function's help, its first line the catalog's line.
// The servers stay connected, one process each, until Close. A tool whose name is not a function name,
// or is taken, stops the import.
func (s *Session) Import(ctx context.Context, tool *mcptool.Tool, servers map[string]Server) error {
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		server := servers[name]

		command := exec.Command(server.Command, server.Args...)
		command.Env, command.Stderr = os.Environ(), os.Stderr

		for key, value := range server.Env {
			command.Env = append(command.Env, key+"="+value)
		}

		client, err := mcp.NewClient(&mcp.Implementation{Name: "browserfriend"}, nil).Connect(ctx, &mcp.CommandTransport{Command: command}, nil)
		if err != nil {
			return fmt.Errorf("server %s: %w", name, err)
		}

		s.mutex.Lock()
		s.imported = append(s.imported, client)
		s.mutex.Unlock()

		for imported, err := range client.Tools(ctx, nil) {
			if err == nil {
				err = add(tool, client, imported)
			}

			if err != nil {
				return fmt.Errorf("server %s: %w", name, err)
			}
		}
	}

	return nil
}

// add adds one imported tool to tool. mcptool refuses a name that is not a function name or is taken by
// panicking; that comes back as the error.
func add(tool *mcptool.Tool, client *mcp.ClientSession, imported *mcp.Tool) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("%v", recovered)
		}
	}()

	var schema mcptool.Object

	data, _ := json.Marshal(imported.InputSchema)
	json.Unmarshal(data, &schema)

	summary, _, _ := strings.Cut(imported.Description, "\n")
	definition := mcptool.Func{Name: imported.Name, Summary: summary, Description: imported.Description, Schema: schema}

	mcptool.Add(tool, definition, func(ctx context.Context, args json.RawMessage) (any, error) {
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}

		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: imported.Name, Arguments: args})
		if err != nil {
			return nil, err
		}

		var text strings.Builder

		for _, content := range result.Content {
			if part, ok := content.(*mcp.TextContent); ok {
				text.WriteString(part.Text)
			}
		}

		if result.IsError {
			return nil, errors.New(text.String())
		}

		return text.String(), nil
	})

	return nil
}
