// Package kit is what the bench commands share: the page folder names, and the other browser tools
// they compare against, installed at pinned versions into a folder of their own (never globally).
package kit

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Packages are the npm packages compared against, at the versions the README's tables were made with.
var Packages = map[string]string{
	"@playwright/mcp":     "0.0.87",
	"@playwright/cli":     "0.1.26",
	"chrome-devtools-mcp": "1.16.0",
	"agent-browser":       "0.45.0",
	"playwriter":          "0.15.1",
}

// BrowserUse is the browser-use version from PyPI, installed with uv.
const BrowserUse = "1.0.12"

// Slug is the folder name for a page's files.
func Slug(pageURL string) string {
	pageURL = strings.TrimPrefix(strings.TrimPrefix(pageURL, "https://"), "http://")
	slug := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(pageURL), "-"), "-")

	return slug[:min(40, len(slug))]
}

// Install puts the npm packages into dir/node_modules with bun, and browser-use into dir/uv with uv
// when withBrowserUse is set, and returns the folder of their commands (dir/bin), to go first on PATH.
// It does nothing for what is already there at the pinned version.
func Install(dir string, withBrowserUse bool) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}

	manifest, _ := json.Marshal(map[string]any{"name": "bench-tools", "private": true, "dependencies": Packages})
	if old, _ := os.ReadFile(filepath.Join(dir, "package.json")); string(old) != string(manifest) {
		os.MkdirAll(dir, 0o755)

		if err := os.WriteFile(filepath.Join(dir, "package.json"), manifest, 0o644); err != nil {
			return "", err
		}

		// Install scripts stay blocked (bun's default): agent-browser's launcher links its native binary
		// on its first run instead, done here so that parallel runs don't race to do it.
		if err := run(dir, nil, "bun", "install"); err != nil {
			return "", err
		}

		if err := run(dir, nil, filepath.Join(dir, "node_modules", ".bin", "agent-browser"), "--version"); err != nil {
			return "", err
		}
	}

	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o755)

	for _, name := range []string{"playwright-mcp", "playwright-cli", "chrome-devtools-mcp", "chrome-devtools", "agent-browser", "playwriter"} {
		os.Remove(filepath.Join(bin, name))

		if err := os.Symlink(filepath.Join(dir, "node_modules", ".bin", name), filepath.Join(bin, name)); err != nil {
			return "", err
		}
	}

	if withBrowserUse {
		uvDir := filepath.Join(dir, "uv")
		env := []string{"UV_TOOL_DIR=" + filepath.Join(uvDir, "tools"), "UV_TOOL_BIN_DIR=" + bin}

		version, _ := exec.Command(filepath.Join(bin, "browser-use"), "--version").Output()
		if !strings.Contains(string(version), BrowserUse) {
			if _, err := exec.LookPath("uv"); err != nil {
				return "", fmt.Errorf("browser-use needs uv (mise exec uv -- go run ...): %w", err)
			}

			if err := run(dir, env, "uv", "tool", "install", "--force", "browser-use=="+BrowserUse); err != nil {
				return "", err
			}
		}
	}

	return bin, nil
}

func run(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)

	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)

	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, output)
	}

	return nil
}
