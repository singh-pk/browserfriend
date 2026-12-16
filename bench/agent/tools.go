package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/bench/kit"
	"github.com/singh-pk/browserfriend/browser"
)

// A setup is what one run's agent gets: MCP servers, or Bash allowed one command line tool only, with
// that tool's skill added to the system prompt, as if the agent had loaded it.
type setup struct {
	servers    map[string]any // MCP servers, by name
	cli        string         // the one command Bash may run, for the CLI tools
	disallowed []string       // tools of a server the agent may not use
	env        []string       // for claude, and so for the CLI's commands
	note       string         // what the harness has set up for the agent, ahead of the skill
	skill      string
	cleanup    func()
}

// titles name the configurations in the tables.
var titles = map[string]string{
	"browserfriend": "browserfriend", "playwright": "Playwright MCP", "devtools": "Chrome DevTools MCP",
	"agent-browser": "agent-browser CLI", "playwright-cli": "playwright-cli", "devtools-cli": "chrome-devtools CLI",
	"browser-use": "browser-use MCP", "playwriter": "Playwriter CLI",
}

var (
	toolBin string            // the folder of the installed tools' commands (bench/kit)
	skills  map[string]string // each CLI's skill, by configuration
	chrome  = browser.Find(browser.Config{})
)

// loadSkills reads each CLI's skill the way its documentation installs it.
func loadSkills(toolsDir string) error {
	command := func(name string, args ...string) (string, error) {
		output, err := exec.Command(filepath.Join(toolBin, name), args...).Output()
		return string(output), err
	}

	core, err := command("agent-browser", "skills", "get", "core") // what its installed SKILL.md stub tells the agent to load first
	if err != nil {
		return err
	}

	playwriterSkill, err := command("playwriter", "skill") // "run playwriter skill to see how to use playwriter"
	if err != nil {
		return err
	}

	// The SKILL.md files that `playwright-cli install --skills` and chrome-devtools-mcp's skills folder install.
	playwrightSkill, err := os.ReadFile(filepath.Join(toolsDir, "node_modules", "playwright-core", "lib", "tools", "skills", "playwright-cli", "SKILL.md"))
	if err != nil {
		return err
	}

	devtoolsSkill, err := os.ReadFile(filepath.Join(toolsDir, "node_modules", "chrome-devtools-mcp", "skills", "chrome-devtools-cli", "SKILL.md"))
	if err != nil {
		return err
	}

	skills = map[string]string{"agent-browser": core, "playwright-cli": string(playwrightSkill), "devtools-cli": string(devtoolsSkill), "playwriter": playwriterSkill}

	return nil
}

// prepare sets up one run of config, with home as its folder.
func prepare(config, home, binary, headless string, pace float64) (setup, error) {
	noCleanup := func() {}
	id := hexID()

	switch config {
	case "playwright":
		return setup{servers: map[string]any{"pw": map[string]any{
			"command": filepath.Join(toolBin, "playwright-mcp"),
			"args":    []string{"--headless", "--isolated", "--executable-path", chrome},
		}}, cleanup: noCleanup}, nil
	case "devtools":
		return setup{servers: map[string]any{"cd": map[string]any{
			"command": filepath.Join(toolBin, "chrome-devtools-mcp"),
			"args":    []string{"--headless", "--isolated", "--executablePath", chrome, "--no-usage-statistics", "--no-performance-crux"},
		}}, cleanup: noCleanup}, nil
	case "agent-browser":
		env := []string{"AGENT_BROWSER_SESSION=bench-" + id, "AGENT_BROWSER_EXECUTABLE_PATH=" + chrome}

		return setup{cli: "agent-browser", env: env, skill: skills[config], note: "Your session is already set (AGENT_BROWSER_SESSION): leave out --session.", cleanup: func() { tool(home, env, "agent-browser", "close") }}, nil
	case "playwright-cli":
		settings, _ := json.Marshal(map[string]any{"browser": map[string]any{"launchOptions": map[string]any{"executablePath": chrome, "headless": true}}})

		os.MkdirAll(filepath.Join(home, ".playwright"), 0o755)

		if err := os.WriteFile(filepath.Join(home, ".playwright", "cli.config.json"), settings, 0o644); err != nil {
			return setup{}, err
		}

		return setup{cli: "playwright-cli", skill: skills[config], cleanup: func() { tool(home, nil, "playwright-cli", "close-all") }}, nil
	case "devtools-cli":
		session := id[:8] + "-" + id[8:]
		if _, err := tool(home, nil, "chrome-devtools", "start", "--sessionId", session, "--headless", "--isolated", "--executablePath", chrome,
			"--usageStatistics=false", "--performanceCrux=false"); err != nil {
			return setup{}, err
		}

		return setup{
			cli: "chrome-devtools", env: []string{"CHROME_DEVTOOLS_SESSION_ID=" + session}, skill: skills[config],
			note:    "Its daemon is already started, with your session set (CHROME_DEVTOOLS_SESSION_ID): leave out start and --sessionId.",
			cleanup: func() { tool(home, nil, "chrome-devtools", "stop", "--sessionId", session) },
		}, nil
	case "playwriter":
		webSocket, stop, err := browser.Headless(chrome)
		if err != nil {
			return setup{}, err
		}

		env := []string{"PLAYWRITER_TELEMETRY=0"}

		created, err := tool(home, env, "playwriter", "session", "new", "--direct", webSocket)
		match := regexp.MustCompile(`Session (\S+) created`).FindStringSubmatch(created)

		if err != nil || match == nil {
			stop()
			return setup{}, fmt.Errorf("playwriter session new: %v %s", err, created)
		}

		return setup{
			cli: "playwriter", env: append(env, "PLAYWRITER_SESSION="+match[1]), skill: skills[config],
			note:    fmt.Sprintf("Your playwriter session is already created on a browser of its own: use `playwriter -s %s -e ...`.", match[1]),
			cleanup: func() { tool(home, env, "playwriter", "session", "delete", match[1]); stop() },
		}, nil
	case "browser-use":
		webSocket, stop, err := browser.Headless(chrome)
		if err != nil {
			return setup{}, err
		}

		// Its own headless Chrome (never the person's), usage reports and feedback off, and only browser_exec.
		env := map[string]string{
			"BU_CDP_WS": webSocket, "BU_NAME": "bench-" + id, "BH_IDLE_TIMEOUT": "60", "ANONYMIZED_TELEMETRY": "false",
			"BH_TELEMETRY": "0", "BROWSER_HARNESS_TELEMETRY": "0", "BROWSER_USE_NO_UPDATE_CHECK": "1",
		}

		return setup{
			servers:    map[string]any{"bu": map[string]any{"command": filepath.Join(toolBin, "browser-use"), "args": []string{"--mcp"}, "env": env}},
			disallowed: []string{"mcp__bu__browser_screenshot", "mcp__bu__browser_login", "mcp__bu__browser_feedback"}, cleanup: stop,
		}, nil
	case "browserfriend":
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return setup{}, err
		}

		port := listener.Addr().(*net.TCPAddr).Port
		listener.Close()

		settings, _ := json.Marshal(map[string]any{"browser": map[string]any{"port": port, "executable": headless}, "timing": map[string]any{"pace": pace}})
		if err := os.WriteFile(filepath.Join(home, "settings.json"), settings, 0o600); err != nil {
			return setup{}, err
		}

		return setup{servers: map[string]any{"bf": map[string]any{"command": binary, "args": []string{"--home", home}}}, cleanup: noCleanup}, nil
	}

	return setup{}, fmt.Errorf("unknown configuration %q", config)
}

// tool runs one of the installed tools' commands in dir, for setting up or cleaning up a run.
func tool(dir string, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, filepath.Join(toolBin, name), args...)

	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)

	output, err := cmd.CombinedOutput()

	return string(output), err
}

func hexID() string {
	id := make([]byte, 8)
	rand.Read(id)

	return hex.EncodeToString(id)
}

// installTools installs the other tools into dir (bench/kit) when a configuration needs them.
func installTools(dir string, configs []string) error {
	for _, config := range configs {
		if config == "browserfriend" {
			continue
		}

		var err error
		if toolBin, err = kit.Install(dir, strings.Contains(strings.Join(configs, ","), "browser-use")); err != nil {
			return err
		}

		return loadSkills(dir)
	}

	return nil
}
