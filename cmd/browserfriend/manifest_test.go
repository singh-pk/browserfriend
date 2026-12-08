package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The repository's root, from this package's folder.
const root = "../.."

func readFile(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func readJSON(t *testing.T, path string, into any) {
	t.Helper()

	if err := json.Unmarshal(readFile(t, path), into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// npmPackage is what package.json says about the project: the one place it is written.
type npmPackage struct {
	Name        string
	Version     string
	Description string
	Homepage    string
	License     string
	Keywords    []string
	Repository  struct{ URL string }
	Bin         map[string]string
	Files       []string
}

// repository is the GitHub address package.json names, without git+ and .git.
func (npm npmPackage) repository() string {
	return strings.TrimSuffix(strings.TrimPrefix(npm.Repository.URL, "git+"), ".git")
}

// owner is the repository's GitHub account.
func (npm npmPackage) owner() string {
	return strings.Split(strings.TrimPrefix(npm.repository(), "https://github.com/"), "/")[0]
}

// Both plugins, the marketplace and the GitHub settings copy package.json (mise run manifests), and
// release.json pins its version: every copy says the same, so changing package.json alone can't leave one
// behind.
func TestManifestsAgree(t *testing.T) {
	var npm npmPackage

	readJSON(t, "package.json", &npm)

	type author struct{ Name string }

	type plugin struct {
		Version     string
		Description string
		Author      author
		Homepage    string
		Repository  string
		License     string
		Keywords    []string
		Interface   struct{ DeveloperName, WebsiteURL string }
	}

	var claude, codex plugin

	readJSON(t, "plugin/.claude-plugin/plugin.json", &claude)
	readJSON(t, "plugin/.codex-plugin/plugin.json", &codex)

	var marketplace struct {
		Owner   author
		Plugins []struct{ Description string }
	}

	readJSON(t, ".claude-plugin/marketplace.json", &marketplace)

	var github struct{ Description, Homepage string }

	readJSON(t, ".github/repository.json", &github)

	var release struct{ Version string }

	readJSON(t, "plugin/release.json", &release)

	wantClaude := plugin{
		Version: npm.Version, Description: npm.Description, Author: author{npm.owner()}, Homepage: npm.Homepage,
		Repository: npm.repository(), License: npm.License, Keywords: npm.Keywords,
	}
	wantCodex := plugin{
		Version: npm.Version, Description: npm.Description, Author: author{npm.owner()}, Homepage: npm.Homepage,
		License: npm.License, Keywords: npm.Keywords,
	}
	wantCodex.Interface.DeveloperName = npm.owner()
	wantCodex.Interface.WebsiteURL = npm.Homepage

	for _, check := range []struct {
		path      string
		got, want any
	}{
		{"plugin/.claude-plugin/plugin.json", claude, wantClaude},
		{"plugin/.codex-plugin/plugin.json", codex, wantCodex},
		{".claude-plugin/marketplace.json owner", marketplace.Owner, author{npm.owner()}},
		{".claude-plugin/marketplace.json description", marketplace.Plugins[0].Description, npm.Description},
		{".github/repository.json", github, struct{ Description, Homepage string }{npm.Description, npm.Homepage}},
		{"plugin/release.json", release.Version, "v" + npm.Version},
	} {
		if !reflect.DeepEqual(check.got, check.want) {
			t.Errorf("%s differs from package.json (run mise run manifests):\n got %+v\nwant %+v", check.path, check.got, check.want)
		}
	}
}

// headline is the claim of how many times fewer tokens browserfriend uses than the other two servers.
var headline = regexp.MustCompile(`([\d.]+)× fewer (?:input )?tokens than Playwright MCP and ([\d.]+)× fewer than Chrome DevTools MCP`)

// The token savings are worked out once, in the README's tagline, from the benchmark: every other place
// that states them says the same, and the tagline stays within the range docs/comparison.md measured.
func TestTokenSavingsAgree(t *testing.T) {
	tagline := headline.FindStringSubmatch(strings.SplitN(string(readFile(t, "README.md")), "\n## ", 2)[0])
	if tagline == nil {
		t.Fatal("README.md: no token saving in the tagline")
	}

	playwright, devtools := tagline[1], tagline[2]

	docs, err := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	if err != nil {
		t.Fatal(err)
	}

	paths := []string{"README.md", "llms.txt", "package.json"}
	for _, doc := range docs {
		paths = append(paths, strings.TrimPrefix(filepath.ToSlash(doc), root+"/"))
	}

	devtoolsAlone := regexp.MustCompile(`([\d.]+)× fewer tokens than Chrome DevTools MCP`)

	for _, path := range paths {
		text := string(readFile(t, path))

		for _, claim := range headline.FindAllStringSubmatch(text, -1) {
			if claim[1] != playwright || claim[2] != devtools {
				t.Errorf("%s says %q; the README's tagline says %s× and %s×", path, claim[0], playwright, devtools)
			}
		}

		for _, claim := range devtoolsAlone.FindAllStringSubmatch(text, -1) {
			if claim[1] != devtools {
				t.Errorf("%s says %q; the README's tagline says %s×", path, claim[0], devtools)
			}
		}
	}

	measured := regexp.MustCompile(`(?m)^\| Tokens vs browserfriend \|.*\| ([\d.]+) – ([\d.]+)× \| ([\d.]+) – ([\d.]+)× \|$`).
		FindStringSubmatch(string(readFile(t, "docs/comparison.md")))
	if measured == nil {
		t.Fatal("docs/comparison.md: no \"Tokens vs browserfriend\" row with a range for each server")
	}

	within := func(server, value, low, high string) {
		number, _ := strconv.ParseFloat(value, 64)
		lowest, _ := strconv.ParseFloat(low, 64)
		highest, _ := strconv.ParseFloat(high, 64)

		if number < lowest || number > highest {
			t.Errorf("the tagline's %s× against %s is outside the measured %s – %s×", value, server, low, high)
		}
	}

	within("Playwright MCP", playwright, measured[1], measured[2])
	within("Chrome DevTools MCP", devtools, measured[3], measured[4])
}

// What users download leaves the website out: the npm package ships only the launcher and its pinned
// release, the plugins' folder holds only what a plugin needs, and the Go module stops at site/.
func TestDownloadsLeaveSiteOut(t *testing.T) {
	var npm npmPackage

	readJSON(t, "package.json", &npm)

	if bin := npm.Bin[npm.Name]; bin != "plugin/launch.js" {
		t.Errorf("package.json bin is %q, not the launcher", bin)
	}

	if want := []string{"plugin/launch.js", "plugin/release.json"}; !slices.Equal(npm.Files, want) {
		t.Errorf("package.json files are %q, want only %q", npm.Files, want)
	}

	pluginFiles := []string{
		".claude-plugin/plugin.json", ".codex-plugin/plugin.json", ".mcp.json", "assets/icon.png",
		"codex-mcp.json", "launch.js", "release.json",
	}

	var found []string

	err := filepath.WalkDir(filepath.Join(root, "plugin"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() == ".DS_Store" {
			return err
		}

		relative, err := filepath.Rel(filepath.Join(root, "plugin"), path)
		found = append(found, filepath.ToSlash(relative))

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(found, pluginFiles) {
		t.Errorf("plugin/ holds %q, want only %q", found, pluginFiles)
	}

	if !bytes.Equal(readFile(t, "plugin/assets/icon.png"), readFile(t, "assets/brand/icon-512.png")) {
		t.Error("plugin/assets/icon.png differs from assets/brand/icon-512.png (bun assets/brand/render.mjs)")
	}

	if !bytes.Contains(readFile(t, "site/go.mod"), []byte("module ")) {
		t.Error("site/go.mod has no module line: the Go module would include the website")
	}
}
