package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/singh-pk/browserfriend"
	"github.com/singh-pk/browserfriend/browser"
)

// doctor checks what browserfriend needs on this computer and prints a line for each, with what to do
// about a problem. It exits 1 when there is one. homeFlag is --home as given, for the commands it
// suggests.
func doctor(home, homeFlag string, stdout io.Writer) error {
	problems := 0

	good := func(format string, args ...any) { fmt.Fprintf(stdout, "✓ "+format+"\n", args...) }
	bad := func(format string, args ...any) {
		problems++

		fmt.Fprintf(stdout, "✗ "+format+"\n", args...)
	}
	note := func(format string, args ...any) { fmt.Fprintf(stdout, "· "+format+"\n", args...) }

	good("browserfriend %s", version)

	again := "browserfriend"
	if homeFlag != "" {
		again += " --home " + homeFlag
	}

	settingsFile := filepath.Join(home, "settings.json")

	config, err := browserfriend.BrowserConfig(home)

	switch {
	case err != nil:
		bad("%s: %v. Fix it, or move it aside to use the defaults.", settingsFile, err)
	case fileExists(settingsFile):
		good("settings: %s", settingsFile)
	default:
		good("settings: the defaults (no %s)", settingsFile)
	}

	if err == nil {
		executable := browser.Find(config)

		if config.Executable != "" && !fileExists(config.Executable) {
			bad("browser: %s, set as browser.executable in %s, does not exist. Fix it, or remove it to use an installed browser.", config.Executable, settingsFile)
		}

		switch {
		case executable == "":
			bad("browser: no %s found. Install Chrome (or Edge, Brave, Chromium), or set browser.kind or browser.executable in %s.", cmp.Or(config.Browser, "chrome"), settingsFile)
		case executable != config.Executable && config.Executable != "":
			good("browser used instead: %s%s", executable, browserVersion(executable))
		default:
			good("browser: %s%s", executable, browserVersion(executable))
		}

		if webSocket := browser.WebSocketURL(config); webSocket != "" {
			good("a browser answers on port %d", config.Port)
		} else {
			note("no browser on port %d now: it starts when your agent first needs it, or with: %s start", config.Port, again)
		}

		note("profile, with your sign-ins: %s", config.ProfileDir)

		if info, ok := readSessionInfo(home); ok && info.answers(context.Background()) {
			note("run's background session is running (process %d), keeping its tabs between programs: %s stop ends it", info.PID, again)
		}
	}

	if node, err := exec.LookPath("node"); err == nil {
		output, _ := exec.Command(node, "--version").Output()
		good("Node %s, for npx and the plugins", strings.TrimSpace(string(output)))
	} else {
		note("no Node: the plugins and npx need it; a client can start this program directly instead (%s setup)", again)
	}

	var found []string

	for _, c := range clients() {
		switch {
		case c.installed():
			good("%s: has browserfriend", c.label)
		case c.found():
			found = append(found, c.name)
			note("%s: found, without browserfriend", c.label)
		}
	}

	if len(found) > 0 {
		note("to add it: %s setup %s", again, strings.Join(found, " "))
	}

	if problems > 0 {
		return exitCode(1)
	}

	return nil
}

// browserVersion is " (Google Chrome 159...)", or "" where the program won't say (Windows).
func browserVersion(executable string) string {
	if runtime.GOOS == "windows" {
		return ""
	}

	output, err := exec.Command(executable, "--version").Output()
	if err != nil {
		return ""
	}

	return " (" + strings.TrimSpace(string(output)) + ")"
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}
