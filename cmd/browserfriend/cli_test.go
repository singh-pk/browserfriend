package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeHome points HOME (and the config folders under it) at a temporary folder, so setup and doctor see
// no client of the person running the tests.
func fakeHome(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("PATH", "") // no claude or codex to find
	t.Setenv("BF_LAUNCHER", "")

	return home
}

func exitStatus(err error) int {
	var code exitCode
	if errors.As(err, &code) {
		return int(code)
	}

	if err != nil {
		return 1
	}

	return 0
}

// The help lists every command; a command it doesn't know exits 2 with the help.
func TestCommands(t *testing.T) {
	var stderr bytes.Buffer

	if err := run([]string{"-h"}, strings.NewReader(""), io.Discard, &stderr); err != nil {
		t.Fatal(err)
	}

	for _, c := range commands {
		if !strings.Contains(stderr.String(), "browserfriend "+c.name) {
			t.Errorf("help leaves out %s:\n%s", c.name, stderr.String())
		}
	}

	var stdout bytes.Buffer
	if err := run([]string{"help"}, strings.NewReader(""), &stdout, io.Discard); err != nil || !strings.Contains(stdout.String(), "browserfriend setup") {
		t.Errorf("help: %v\n%s", err, stdout.String())
	}

	stderr.Reset()

	if err := run([]string{"strat"}, strings.NewReader(""), io.Discard, &stderr); exitStatus(err) != 2 || !strings.Contains(stderr.String(), `no command "strat"`) {
		t.Errorf("unknown command: %v\n%s", err, stderr.String())
	}
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		var stdout bytes.Buffer
		if err := run(args, strings.NewReader(""), &stdout, io.Discard); err != nil || stdout.String() != "browserfriend dev\n" {
			t.Errorf("%q: %v %q", args, err, stdout.String())
		}
	}
}

func TestProgramSource(t *testing.T) {
	file := filepath.Join(t.TempDir(), "program.js")
	os.WriteFile(file, []byte("return 'from a file'"), 0o600)

	for _, c := range []struct {
		eval  string
		args  []string
		stdin string
		want  string
		fails bool
	}{
		{eval: "return 1", want: "return 1"},
		{args: []string{file}, want: "return 'from a file'"},
		{args: []string{"-"}, stdin: "return 'from stdin'", want: "return 'from stdin'"},
		{eval: "return 1", args: []string{file}, fails: true},
		{fails: true},
		{args: []string{file, file}, fails: true},
		{args: []string{filepath.Join(t.TempDir(), "missing.js")}, fails: true},
	} {
		got, err := programSource(c.eval, c.args, strings.NewReader(c.stdin))
		if (err != nil) != c.fails || got != c.want {
			t.Errorf("programSource(%q, %q): %q %v", c.eval, c.args, got, err)
		}
	}
}

// run runs a program in a session of its own and prints the result as the agent reads it; a program
// that fails prints why and exits 1. Neither needs a browser.
func TestRunCommand(t *testing.T) {
	home := sessionHome(t)

	var stdout, stderr bytes.Buffer
	if err := run([]string{"run", "--home", home, "-e", "return [{a: 1, b: 'x'}, {a: 2, b: 'y'}]"}, strings.NewReader(""), &stdout, &stderr); err != nil || stdout.String() != "a,b\n1,x\n2,y\n" {
		t.Errorf("run: %v %q %s", err, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()

	err := run([]string{"--home", home, "run", "-"}, strings.NewReader("throw new Error('nope')"), &stdout, &stderr)
	if exitStatus(err) != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "nope") {
		t.Errorf("failing program: %v %q %q", err, stdout.String(), stderr.String())
	}

	if err := run([]string{"run", "--home", home}, strings.NewReader(""), io.Discard, io.Discard); exitStatus(err) != 2 {
		t.Errorf("run with no program: %v", err)
	}
}

// serverCommand is npx with the latest release for a copy from npm, this program otherwise, with
// --home made absolute.
func TestServerCommand(t *testing.T) {
	t.Setenv("BF_LAUNCHER", "node")

	if got, _ := serverCommand("", ""); strings.Join(got, " ") != "npx -y browserfriend@latest" {
		t.Errorf("from npm: %q", got)
	}

	t.Chdir(t.TempDir())

	got, _ := serverCommand("folder", "")
	if len(got) != 5 || got[3] != "--home" || !filepath.IsAbs(got[4]) || filepath.Base(got[4]) != "folder" {
		t.Errorf("with --home: %q", got)
	}

	got, _ = serverCommand("", "~/project.json")
	if home, _ := os.UserHomeDir(); len(got) != 5 || got[3] != "--config" || got[4] != filepath.Join(home, "project.json") {
		t.Errorf("with --config: %q", got)
	}

	t.Setenv("BF_LAUNCHER", "")

	executable, _ := os.Executable()
	executable, _ = filepath.EvalSymlinks(executable)

	if got, _ := serverCommand("", ""); len(got) != 1 || got[0] != executable {
		t.Errorf("installed with Go: %q, want %s", got, executable)
	}
}

// setup adds an entry to a client's settings file and keeps the rest of it, in its order, with the
// file before kept next to it. A second run leaves it be; a file with comments is not touched.
func TestSetupJSON(t *testing.T) {
	home := fakeHome(t)
	t.Setenv("BF_LAUNCHER", "node")

	file := filepath.Join(home, ".cursor", "mcp.json")
	os.MkdirAll(filepath.Dir(file), 0o700)

	before := `{
  "zebra": true,
  "mcpServers": {
    "other": { "command": "other-server" }
  },
  "apple": [1, 2]
}
`
	os.WriteFile(file, []byte(before), 0o644)

	var stdout bytes.Buffer
	if err := setup("", "", nil, false, &stdout); err != nil {
		t.Fatalf("setup: %v\n%s", err, stdout.String())
	}

	want := `{
  "zebra": true,
  "mcpServers": {
    "other": {
      "command": "other-server"
    },
    "browserfriend": {
      "command": "npx",
      "args": [
        "-y",
        "browserfriend@latest"
      ]
    }
  },
  "apple": [
    1,
    2
  ]
}
`
	if got, _ := os.ReadFile(file); string(got) != want {
		t.Errorf("mcp.json:\n%s\nwant:\n%s", got, want)
	}

	if kept, _ := os.ReadFile(file + ".before-browserfriend"); string(kept) != before {
		t.Errorf("the file before was not kept: %q", kept)
	}

	if info, _ := os.Stat(file); runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Errorf("mode %v, want the file's own 0644", info.Mode().Perm())
	}

	stdout.Reset()

	if err := setup("", "", []string{"cursor"}, false, &stdout); err != nil || !strings.Contains(stdout.String(), "Cursor: has browserfriend already") {
		t.Errorf("second setup: %v %s", err, stdout.String())
	}

	// Gemini's settings have a comment: left as they are, the entry shown to add by hand.
	gemini := filepath.Join(home, ".gemini", "settings.json")
	os.MkdirAll(filepath.Dir(gemini), 0o700)

	commented := "{\n  // mine\n  \"theme\": \"dark\"\n}\n"
	os.WriteFile(gemini, []byte(commented), 0o600)
	stdout.Reset()

	err := setup("", "", []string{"gemini"}, false, &stdout)
	if got, _ := os.ReadFile(gemini); err == nil || string(got) != commented || !strings.Contains(stdout.String(), `"browserfriend": {`) {
		t.Errorf("commented file: %v %q\n%s", err, got, stdout.String())
	}
}

// With no file yet, setup makes one; VS Code's names the entry's type under servers. --dry-run only
// shows it.
func TestSetupNewFile(t *testing.T) {
	fakeHome(t)
	t.Setenv("BF_LAUNCHER", "node")

	config, _ := os.UserConfigDir()
	file := filepath.Join(config, "Code", "User", "mcp.json")

	var stdout bytes.Buffer
	if err := setup("", "", []string{"vscode"}, true, &stdout); err != nil || !strings.Contains(stdout.String(), "would add") {
		t.Fatalf("dry run: %v %s", err, stdout.String())
	}

	if _, err := os.Stat(file); err == nil {
		t.Fatal("--dry-run wrote the file")
	}

	if err := setup("", "", []string{"vscode"}, false, io.Discard); err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(file)
	if !strings.Contains(string(got), `"servers": {`) || !strings.Contains(string(got), `"type": "stdio"`) {
		t.Errorf("mcp.json:\n%s", got)
	}

	if _, err := os.Stat(file + ".before-browserfriend"); err == nil {
		t.Error("a new file has no before to keep")
	}
}

// Claude Code and Codex get their plugins with their own commands; with --home, a server instead, as a
// plugin can't be given one. A client name setup doesn't know is an error.
func TestSetupPlugins(t *testing.T) {
	fakeHome(t)
	t.Setenv("BF_LAUNCHER", "node")

	var stdout bytes.Buffer
	if err := setup("", "", []string{"claude-code", "codex"}, true, &stdout); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"Claude Code: would run claude plugin marketplace add singh-pk/browserfriend",
		"Claude Code: would run claude plugin install browserfriend@browserfriend",
		"Codex: would run codex plugin add browserfriend@browserfriend",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("missing %q:\n%s", want, stdout.String())
		}
	}

	stdout.Reset()

	folder := t.TempDir()
	if err := setup(folder, "", []string{"claude-code"}, true, &stdout); err != nil || !strings.Contains(stdout.String(), "claude mcp add --scope user browserfriend -- npx -y browserfriend@latest --home "+folder) {
		t.Errorf("with --home: %v\n%s", err, stdout.String())
	}

	// A copy not from npm adds itself, not the plugin, which would run the npm package.
	t.Setenv("BF_LAUNCHER", "")
	stdout.Reset()

	executable, _ := os.Executable()
	executable, _ = filepath.EvalSymlinks(executable)

	if err := setup("", "", []string{"codex"}, true, &stdout); err != nil || !strings.Contains(stdout.String(), "codex mcp add browserfriend -- "+executable+"\n") {
		t.Errorf("not from npm: %v\n%s", err, stdout.String())
	}

	if err := setup("", "", []string{"netscape"}, true, io.Discard); err == nil || !strings.Contains(err.Error(), "the clients are claude-code, codex") {
		t.Errorf("unknown client: %v", err)
	}
}

// doctor says what is wrong and exits 1: here settings it refuses, then a browser that isn't there.
func TestDoctor(t *testing.T) {
	fakeHome(t)

	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"guard": "maybe"}`), 0o600)

	var stdout bytes.Buffer
	if err := doctor(home, home, &stdout); exitStatus(err) != 1 || !strings.Contains(stdout.String(), "✗ "+filepath.Join(home, "settings.json")) {
		t.Errorf("bad settings: %v\n%s", err, stdout.String())
	}

	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"browser": {"executable": "/no/such/chrome"}}`), 0o600)
	stdout.Reset()

	if err := doctor(home, home, &stdout); exitStatus(err) != 1 || !strings.Contains(stdout.String(), "✗ browser: /no/such/chrome, set as browser.executable") || !strings.Contains(stdout.String(), "✓ browserfriend dev") {
		t.Errorf("missing browser: %v\n%s", err, stdout.String())
	}
}

// setup runs the client's own commands: a marketplace added already is fine, a failed install is not.
func TestSetupRunsPlugin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude is a shell script")
	}

	home := fakeHome(t)
	t.Setenv("BF_LAUNCHER", "node")

	bin := filepath.Join(home, "bin")
	log := filepath.Join(home, "claude.log")

	os.MkdirAll(bin, 0o700)
	t.Setenv("PATH", bin)

	// The fake claude logs its arguments, says the marketplace is there already, and fails the install
	// when FAIL_INSTALL is set.
	script := `#!/bin/sh
echo "$@" >> ` + log + `
case "$*" in
  "plugin marketplace add"*) echo "Marketplace 'browserfriend' is already installed"; exit 1 ;;
  "plugin install"*) [ -n "$FAIL_INSTALL" ] && { echo "no network"; exit 1; } ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	if err := setup("", "", nil, false, &stdout); err != nil {
		t.Fatalf("%v\n%s", err, stdout.String())
	}

	if data, _ := os.ReadFile(log); string(data) != "plugin marketplace add singh-pk/browserfriend\nplugin install browserfriend@browserfriend\n" {
		t.Errorf("ran:\n%s", data)
	}

	if !strings.Contains(stdout.String(), "Restart the clients") {
		t.Errorf("no restart note:\n%s", stdout.String())
	}

	t.Setenv("FAIL_INSTALL", "1")
	stdout.Reset()

	err := setup("", "", []string{"claude-code"}, false, &stdout)
	if err == nil || err.Error() != "not set up: Claude Code" || !strings.Contains(stdout.String(), "no network") {
		t.Errorf("failed install: %v\n%s", err, stdout.String())
	}
}

// Flags go anywhere among a command's words; after --, everything is a word.
func TestParseAmong(t *testing.T) {
	for _, c := range []struct {
		args, words []string
		dryRun      bool
	}{
		{[]string{"cursor", "--dry-run", "vscode"}, []string{"cursor", "vscode"}, true},
		{[]string{"--dry-run", "cursor"}, []string{"cursor"}, true},
		{[]string{"cursor", "--", "--dry-run"}, []string{"cursor", "--dry-run"}, false},
		{[]string{"-"}, []string{"-"}, false},
		{nil, nil, false},
	} {
		var o options

		words, err := parseAmong(flagSet("setup", &o, io.Discard), c.args)
		if err != nil || !slices.Equal(words, c.words) || o.dryRun != c.dryRun {
			t.Errorf("%q: %q dry-run %v, %v", c.args, words, o.dryRun, err)
		}
	}
}
