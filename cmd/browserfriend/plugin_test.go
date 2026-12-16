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
// hash differs is never run or kept. Started from npm, it runs the binary npm installed in the platform's
// package, if that is the pinned version.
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

	launch := func(version, from, pluginDir string) (*mcp.ClientSession, error) {
		os.MkdirAll(pluginDir, 0o755)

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
		client, err := launch("v9.9.9", "good", t.TempDir())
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

	client, err := launch("v9.10.0", "good", t.TempDir()) // an update
	if err != nil {
		t.Fatal(err)
	}

	client.Close()

	if bins, _ := os.ReadDir(filepath.Join(dir, "home", ".browserfriend", "bin")); len(bins) != 1 || bins[0].Name() != "v9.10.0" || gets.Load() != 2 {
		t.Errorf("after the update: %v, %d downloads", bins, gets.Load())
	}

	if _, err := launch("v9.9.8", "tampered", t.TempDir()); err == nil || gets.Load() != 3 {
		t.Fatalf("a tampered binary ran (or was never fetched): %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "home", ".browserfriend", "bin", "v9.9.8")); !os.IsNotExist(err) {
		t.Errorf("a tampered binary was kept: %v", err)
	}

	// The npm package, with the platform's package npm installed beside it (node_modules/browserfriend-<platform>).
	for _, test := range []struct {
		installed string
		downloads int32
	}{{"9.11.0", 0}, {"9.10.9", 1}} { // the same version as the launcher's, then another one
		modules := filepath.Join(t.TempDir(), "node_modules")
		installed := filepath.Join(modules, "browserfriend-"+platform)
		os.MkdirAll(installed, 0o755)
		os.WriteFile(filepath.Join(installed, "package.json"), []byte(`{ "version": "`+test.installed+`" }`), 0o644)
		os.WriteFile(filepath.Join(installed, "browserfriend"+extension), bin, 0o755)

		before := gets.Load()

		client, err := launch("v9.11.0", "good", filepath.Join(modules, "browserfriend", "plugin"))
		if err != nil {
			t.Fatalf("from browserfriend-%s %s: %v", platform, test.installed, err)
		}

		client.Close()

		if downloads := gets.Load() - before; downloads != test.downloads {
			t.Errorf("from browserfriend-%s %s: %d downloads, want %d", platform, test.installed, downloads, test.downloads)
		}
	}
}
