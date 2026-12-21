package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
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

// npmPackage is the part of package.json that decides what the npm package ships.
type npmPackage struct {
	Name                 string
	Version              string
	Bin                  map[string]string
	Files                []string
	OptionalDependencies map[string]string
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

// What users download leaves the website out: the npm package ships only the launcher and the release it
// pins (the same version as package.json), the plugins' folder holds only what a plugin needs, and the Go
// module stops at site/. (The plugins' manifests are package.json's copies, checked by mise run lint.)
func TestDownloadsLeaveSiteOut(t *testing.T) {
	var npm npmPackage

	readJSON(t, "package.json", &npm)

	if bin := npm.Bin[npm.Name]; bin != "plugin/launch.js" {
		t.Errorf("package.json bin is %q, not the launcher", bin)
	}

	if want := []string{"plugin/launch.js", "plugin/release.json"}; !slices.Equal(npm.Files, want) {
		t.Errorf("package.json files are %q, want only %q", npm.Files, want)
	}

	var release struct {
		Version string
		SHA256  map[string]string
	}

	readJSON(t, "plugin/release.json", &release)

	if release.Version != "v"+npm.Version {
		t.Errorf("plugin/release.json pins %s, package.json is %s (mise run release-files)", release.Version, npm.Version)
	}

	// npm installs the binary from the platform's package: one for each binary the release pins, at
	// exactly this version.
	want := map[string]string{}
	for platform := range release.SHA256 {
		want["browserfriend-"+platform] = npm.Version
	}

	if !maps.Equal(npm.OptionalDependencies, want) {
		t.Errorf("package.json optionalDependencies are %v, want %v (mise run release-files)", npm.OptionalDependencies, want)
	}

	pluginFiles := []string{
		".claude-plugin/plugin.json", ".codex-plugin/plugin.json", ".cursor-plugin/plugin.json", ".mcp.json",
		"assets/icon.png", "codex-mcp.json", "launch.js", "release.json",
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

	if !bytes.Contains(readFile(t, "site/go.mod"), []byte("module ")) {
		t.Error("site/go.mod has no module line: the Go module would include the website")
	}
}

// The icons are rendered from assets/brand's SVGs (bun assets/brand/render.mjs), which records each SVG's
// hash and every file it made, with its size, in rendered.json. An SVG that has changed since, a missing
// file, one of the wrong size, or two copies of one icon that differ fail here, so no icon (the plugins'
// included) shows an older drawing.
func TestIconsRendered(t *testing.T) {
	var rendered struct {
		Sources map[string]string
		Outputs []struct {
			File  string
			From  string
			Sizes []int
		}
	}

	readJSON(t, "assets/brand/rendered.json", &rendered)

	for name, want := range rendered.Sources {
		sum := sha256.Sum256(readFile(t, "assets/brand/"+name))
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("assets/brand/%s changed since its icons were rendered: run bun assets/brand/render.mjs", name)
		}
	}

	// Files rendered from one SVG at one size are one image: the plugins' icon is icon-512.png.
	first := map[string]string{}

	for _, output := range rendered.Outputs {
		key := fmt.Sprint(output.From, output.Sizes)
		if earlier, ok := first[key]; !ok {
			first[key] = output.File
		} else if !bytes.Equal(readFile(t, output.File), readFile(t, earlier)) {
			t.Errorf("%s differs from %s, rendered from the same SVG at the same size", output.File, earlier)
		}

		if _, ok := rendered.Sources[output.From]; !ok {
			t.Errorf("%s comes from %s, which rendered.json has no hash for", output.File, output.From)
		}

		if got := iconSizes(t, output.File); !slices.Equal(got, output.Sizes) {
			t.Errorf("%s is %v px, rendered.json says %v (bun assets/brand/render.mjs)", output.File, got, output.Sizes)
		}
	}
}

// iconSizes is the width of each image in a square PNG, or in an .ico of PNGs.
func iconSizes(t *testing.T, path string) []int {
	t.Helper()

	data := readFile(t, path)

	if !strings.HasSuffix(path, ".ico") {
		return []int{squarePNG(t, path, data)}
	}

	if len(data) < 6 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		t.Fatalf("%s: not an .ico", path)
	}

	var sizes []int

	for i := range int(binary.LittleEndian.Uint16(data[4:])) {
		entry := data[6+16*i:]
		length, offset := binary.LittleEndian.Uint32(entry[8:]), binary.LittleEndian.Uint32(entry[12:])
		sizes = append(sizes, squarePNG(t, path, data[offset:offset+length]))
	}

	return sizes
}

// squarePNG is a square PNG's width.
func squarePNG(t *testing.T, path string, data []byte) int {
	t.Helper()

	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != config.Height {
		t.Fatalf("%s: not a square PNG (%v)", path, err)
	}

	return config.Width
}
