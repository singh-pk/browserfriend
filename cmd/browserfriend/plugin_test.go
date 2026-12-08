package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A client starts the plugin's launch.js (../../plugin): it downloads the pinned binary once, checks its hash, and the server
// answers over stdio. An update downloads the new version and removes the old one. A binary whose
// hash differs is never run or kept.
func TestLaunch(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}

	dir := t.TempDir()

	executable := filepath.Join(dir, "browserfriend")
	if output, err := exec.Command("go", "build", "-o", executable, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, output)
	}

	bin, _ := os.ReadFile(executable)
	sum := sha256.Sum256(bin)
	arch := map[string]string{"amd64": "amd64", "arm64": "arm64"}[runtime.GOARCH]
	platform, extension := runtime.GOOS+"-"+arch, map[bool]string{true: ".exe"}[runtime.GOOS == "windows"]

	var gets atomic.Int32

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)

		switch r.URL.Path {
		case "/good/browserfriend-" + platform + extension:
			w.Write(bin)
		case "/tampered/browserfriend-" + platform + extension:
			w.Write(append([]byte("tampered"), bin...))
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()

	launch := func(version, from string) (*mcp.ClientSession, error) {
		pluginDir := t.TempDir()
		launcher, _ := os.ReadFile("../../plugin/launch.js")
		os.WriteFile(filepath.Join(pluginDir, "launch.js"), launcher, 0o644)

		release, _ := json.Marshal(map[string]any{"version": version, "url": site.URL + "/" + from + "/", "sha256": map[string]string{platform: hex.EncodeToString(sum[:])}})
		os.WriteFile(filepath.Join(pluginDir, "release.json"), release, 0o644)

		home := filepath.Join(dir, "home")
		cmd := exec.Command(node, filepath.Join(pluginDir, "launch.js"), "--home", filepath.Join(home, "bf"))
		cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "BF_BIN=")
		cmd.Stderr = t.Output()

		return mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), &mcp.CommandTransport{Command: cmd}, nil)
	}

	for i := range 2 { // the second start uses the kept binary
		client, err := launch("v9.9.9", "good")
		if err != nil {
			t.Fatalf("start %d: %v", i, err)
		}

		tools, err := client.ListTools(t.Context(), nil)
		if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "bf" {
			t.Fatalf("tools: %v %v", tools, err)
		}

		client.Close()
	}

	if downloads := gets.Load(); downloads != 1 {
		t.Errorf("downloads: %d, want 1", downloads)
	}

	client, err := launch("v9.10.0", "good") // an update
	if err != nil {
		t.Fatal(err)
	}

	client.Close()

	if bins, _ := os.ReadDir(filepath.Join(dir, "home", ".browserfriend", "bin")); len(bins) != 1 || bins[0].Name() != "v9.10.0" || gets.Load() != 2 {
		t.Errorf("after the update: %v, %d downloads", bins, gets.Load())
	}

	if _, err := launch("v9.9.8", "tampered"); err == nil || gets.Load() != 3 {
		t.Fatalf("a tampered binary ran (or was never fetched): %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "home", ".browserfriend", "bin", "v9.9.8")); !os.IsNotExist(err) {
		t.Errorf("a tampered binary was kept: %v", err)
	}
}

// manifest is the part of package.json, release.json and the plugin manifests that has to agree.
type manifest struct {
	Version string
	Bin     map[string]string
}

// The npm package and both plugins ship one launcher pinned to one release, and the release workflow
// bumps them together: their versions agree, and the npm bin is the launcher.
func TestVersionsAgree(t *testing.T) {
	read := func(path string) manifest {
		var parsed manifest

		data, err := os.ReadFile(filepath.Join("../..", path))
		if err == nil {
			err = json.Unmarshal(data, &parsed)
		}

		if err != nil {
			t.Fatal(err)
		}

		return parsed
	}

	npm := read("package.json")
	if bin := npm.Bin["browserfriend"]; bin != "plugin/launch.js" {
		t.Errorf("package.json bin is %q, not the launcher", bin)
	}

	for path, want := range map[string]string{
		"plugin/release.json":               "v" + npm.Version,
		"plugin/.claude-plugin/plugin.json": npm.Version,
		"plugin/.codex-plugin/plugin.json":  npm.Version,
	} {
		if got := read(path).Version; got != want {
			t.Errorf("%s has version %q, package.json %q", path, got, npm.Version)
		}
	}
}
