package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A client is an MCP client browserfriend can be added to: with its own plugin commands (Claude Code,
// Codex), or by a browserfriend entry in its JSON settings file.
type client struct {
	name, label string
	found       func() bool   // the client is installed here
	installed   func() bool   // it already has browserfriend
	file        func() string // a JSON settings file to add an entry to; nil for plugin clients
	key         string        // the file's servers object: mcpServers, or servers in VS Code
	stdio       bool          // the entry names its type, as VS Code wants
	plugin      [][]string    // the commands that install the plugin
	mcpAdd      []string      // the command that adds a server instead: with flags, or not from npm
}

func clients() []client {
	userHome, _ := os.UserHomeDir()
	config, _ := os.UserConfigDir() // ~/Library/Application Support, ~/.config, %AppData%
	inHome := func(parts ...string) string { return filepath.Join(append([]string{userHome}, parts...)...) }
	inConfig := func(parts ...string) string { return filepath.Join(append([]string{config}, parts...)...) }
	dirExists := func(path string) func() bool {
		return func() bool { info, err := os.Stat(path); return err == nil && info.IsDir() }
	}
	onPath := func(name string) func() bool { return func() bool { _, err := exec.LookPath(name); return err == nil } }

	jsonClient := func(name, label, dir, file, key string, stdio bool) client {
		c := client{name: name, label: label, found: dirExists(dir), file: func() string { return file }, key: key, stdio: stdio}
		c.installed = func() bool { _, has, _ := readEntry(file, key); return has }

		return c
	}

	return []client{
		{
			name: "claude-code", label: "Claude Code", found: onPath("claude"),
			installed: func() bool {
				data, _ := os.ReadFile(inHome(".claude", "plugins", "installed_plugins.json"))
				if bytes.Contains(data, []byte(`"browserfriend@browserfriend"`)) {
					return true
				}

				data, _ = os.ReadFile(inHome(".claude.json"))

				return bytes.Contains(data, []byte(`"browserfriend": {`)) || bytes.Contains(data, []byte(`"browserfriend":{`))
			},
			plugin: [][]string{{"claude", "plugin", "marketplace", "add", "singh-pk/browserfriend"}, {"claude", "plugin", "install", "browserfriend@browserfriend"}},
			mcpAdd: []string{"claude", "mcp", "add", "--scope", "user", "browserfriend", "--"},
		},
		{
			name: "codex", label: "Codex", found: onPath("codex"),
			installed: func() bool {
				data, _ := os.ReadFile(inHome(".codex", "config.toml"))
				return bytes.Contains(data, []byte(`plugins."browserfriend@browserfriend"`)) || bytes.Contains(data, []byte("[mcp_servers.browserfriend]"))
			},
			plugin: [][]string{{"codex", "plugin", "marketplace", "add", "singh-pk/browserfriend"}, {"codex", "plugin", "add", "browserfriend@browserfriend"}},
			mcpAdd: []string{"codex", "mcp", "add", "browserfriend", "--"},
		},
		jsonClient("cursor", "Cursor", inHome(".cursor"), inHome(".cursor", "mcp.json"), "mcpServers", false),
		jsonClient("claude-desktop", "Claude Desktop", inConfig("Claude"), inConfig("Claude", "claude_desktop_config.json"), "mcpServers", false),
		jsonClient("vscode", "VS Code", inConfig("Code", "User"), inConfig("Code", "User", "mcp.json"), "servers", true),
		jsonClient("windsurf", "Windsurf", inHome(".codeium", "windsurf"), inHome(".codeium", "windsurf", "mcp_config.json"), "mcpServers", false),
		jsonClient("gemini", "Gemini CLI", inHome(".gemini"), inHome(".gemini", "settings.json"), "mcpServers", false),
	}
}

// serverCommand is how a client should start browserfriend: npx with the latest release when this
// copy came from npm (the launcher says so), so updates keep coming; otherwise this program itself.
// --home and --config are passed on, as absolute paths.
func serverCommand(home, config string) ([]string, error) {
	command := []string{"npx", "-y", "browserfriend@latest"}

	if os.Getenv("BF_LAUNCHER") != "node" {
		executable, err := os.Executable()
		if err != nil {
			return nil, err
		}

		if executable, err = filepath.EvalSymlinks(executable); err != nil {
			return nil, err
		}

		command = []string{executable}
	}

	for _, flag := range []struct{ name, path string }{{"--home", home}, {"--config", config}} {
		if flag.path == "" {
			continue
		}

		path, err := homeFolder(flag.path)
		if err != nil {
			return nil, err
		}

		if path, err = filepath.Abs(path); err != nil {
			return nil, err
		}

		command = append(command, flag.name, path)
	}

	return command, nil
}

// setup adds browserfriend to the clients named, or to every client found here, started with home and
// config when they are set. A client that has it already is left as it is. With dryRun it only says
// what it would do.
func setup(home, config string, names []string, dryRun bool, stdout io.Writer) error {
	all := clients()

	for _, name := range names {
		if !slices.ContainsFunc(all, func(c client) bool { return c.name == name }) {
			var known []string
			for _, c := range all {
				known = append(known, c.name)
			}

			return fmt.Errorf("no client %q: the clients are %s", name, strings.Join(known, ", "))
		}
	}

	command, err := serverCommand(home, config)
	if err != nil {
		return err
	}

	var failed []string

	for _, c := range all {
		named := slices.Contains(names, c.name)
		if len(names) > 0 && !named || len(names) == 0 && !c.found() {
			continue
		}

		if c.installed() {
			fmt.Fprintf(stdout, "%s: has browserfriend already\n", c.label)
			continue
		}

		var err error
		if c.file != nil {
			err = addEntry(c, command, dryRun, stdout)
		} else {
			err = addPlugin(c, home != "" || config != "", command, dryRun, stdout)
		}

		if err != nil {
			fmt.Fprintf(stdout, "%s: %v\n", c.label, err)
			failed = append(failed, c.label)
		}
	}

	switch {
	case len(failed) > 0:
		return fmt.Errorf("not set up: %s", strings.Join(failed, ", "))
	case !dryRun:
		fmt.Fprintln(stdout, "Restart the clients set up here, then ask your agent to open a page.")
	}

	return nil
}

// addPlugin installs the client's plugin with its own commands when this copy came from npm. Otherwise
// it adds browserfriend as a server: the plugin would run the npm package, not the program installed
// here, and a plugin can't be given flags (flagged: --home or --config is set).
func addPlugin(c client, flagged bool, command []string, dryRun bool, stdout io.Writer) error {
	steps := c.plugin
	if flagged || os.Getenv("BF_LAUNCHER") != "node" {
		steps = [][]string{append(slices.Clone(c.mcpAdd), command...)}
	}

	for _, step := range steps {
		fmt.Fprintf(stdout, "%s: %s %s\n", c.label, map[bool]string{true: "would run", false: "running"}[dryRun], strings.Join(step, " "))

		if dryRun {
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		output, err := exec.CommandContext(ctx, step[0], step[1:]...).CombinedOutput()

		cancel()

		// Adding a marketplace that is there already is not a failure: the install after it decides.
		if err != nil && !(slices.Contains(step, "marketplace") && strings.Contains(strings.ToLower(string(output)), "already")) {
			return fmt.Errorf("%s failed: %v %s", strings.Join(step, " "), err, strings.TrimSpace(string(output)))
		}
	}

	return nil
}

// addEntry adds browserfriend to the client's JSON settings file, keeping everything else in it as it
// was, in its order. The file before is kept next to it, with .before-browserfriend added. A file that
// is not plain JSON (comments, trailing commas) is left alone: the entry is shown to add by hand.
func addEntry(c client, command []string, dryRun bool, stdout io.Writer) error {
	file := c.file()

	entry := object{{"command", mustRaw(command[0])}, {"args", mustRaw(append([]string{}, command[1:]...))}}
	if c.stdio {
		entry = append(object{{"type", mustRaw("stdio")}}, entry...)
	}

	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	top := object{}
	if len(bytes.TrimSpace(data)) > 0 {
		if top, err = parseObject(data); err != nil {
			hand, _ := object{{c.key, object{{"browserfriend", entry.raw()}}.raw()}}.indent()
			return fmt.Errorf("%s is not plain JSON (%v), so it was left as it is. Add this to it by hand:\n%s", file, err, hand)
		}
	}

	servers := object{}
	if raw, ok := top.get(c.key); ok {
		if servers, err = parseObject(raw); err != nil {
			return fmt.Errorf("%s: %s is not an object", file, c.key)
		}
	}

	servers.set("browserfriend", entry.raw())
	top.set(c.key, servers.raw())

	out, err := top.indent()
	if err != nil {
		return err
	}

	if dryRun {
		shown, _ := object{{"browserfriend", entry.raw()}}.indent()
		fmt.Fprintf(stdout, "%s: would add this under %q in %s:\n%s", c.label, c.key, file, shown)

		return nil
	}

	mode := os.FileMode(0o600)

	if data != nil {
		if info, err := os.Stat(file); err == nil {
			mode = info.Mode().Perm()
		}

		if err := os.WriteFile(file+".before-browserfriend", data, mode); err != nil {
			return err
		}
	} else if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}

	if err := os.WriteFile(file, out, mode); err != nil {
		return err
	}

	fmt.Fprintf(stdout, "%s: added browserfriend to %s\n", c.label, file)

	return nil
}

// readEntry reads the browserfriend entry of file's servers object (key), if it has one.
func readEntry(file, key string) (json.RawMessage, bool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, false, err
	}

	top, err := parseObject(data)
	if err != nil {
		return nil, bytes.Contains(data, []byte(`"browserfriend"`)), err // not plain JSON: the name will do
	}

	raw, ok := top.get(key)
	if !ok {
		return nil, false, nil
	}

	servers, err := parseObject(raw)
	if err != nil {
		return nil, false, err
	}

	entry, ok := servers.get("browserfriend")

	return entry, ok, nil
}

// object is a JSON object that keeps its members in their order, so a settings file edited here reads
// as it did, with one member added.
type object []member

type member struct {
	key   string
	value json.RawMessage
}

func parseObject(data []byte) (object, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))

	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, errors.New("not a JSON object")
	}

	var o object

	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}

		key, _ := token.(string)

		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}

		o = append(o, member{key, value})
	}

	if _, err := decoder.Token(); err != nil { // the closing brace
		return nil, err
	}

	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("more after the object")
	}

	return o, nil
}

func (o object) get(key string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.key == key {
			return m.value, true
		}
	}

	return nil, false
}

// set changes key's value where it is, or adds it at the end.
func (o *object) set(key string, value json.RawMessage) {
	for i := range *o {
		if (*o)[i].key == key {
			(*o)[i].value = value
			return
		}
	}

	*o = append(*o, member{key, value})
}

// raw is the object as compact JSON.
func (o object) raw() json.RawMessage {
	var buffer bytes.Buffer

	buffer.WriteByte('{')

	for i, m := range o {
		if i > 0 {
			buffer.WriteByte(',')
		}

		key, _ := json.Marshal(m.key)
		buffer.Write(key)
		buffer.WriteByte(':')
		buffer.Write(m.value)
	}

	buffer.WriteByte('}')

	return buffer.Bytes()
}

// indent is the object as JSON indented by two spaces, ending in a newline.
func (o object) indent() ([]byte, error) {
	var buffer bytes.Buffer
	if err := json.Indent(&buffer, o.raw(), "", "  "); err != nil {
		return nil, err
	}

	return append(buffer.Bytes(), '\n'), nil
}

func mustRaw(value any) json.RawMessage {
	data, _ := json.Marshal(value)
	return data
}
