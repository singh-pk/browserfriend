// Command compete writes the page snapshots of the other browser tools for the token comparison
// (bench/README.md, stage A): each tool opens each URL in its own headless Chrome, as its CLI or MCP
// server does by default, and its snapshot output is written as the agent would read it, to
// out/<page>/full-<tool>.txt, next to bench/snapshot's files, for bench/count. The tools are installed
// at pinned versions into -tools (bench/kit). camofox-browser is a server of its own, started apart (see
// bench/README.md), and read only when -camofox gives its address.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/singh-pk/browserfriend/bench/kit"
	"github.com/singh-pk/browserfriend/browser"
)

// settle is how long each tool waits after the page loads before its snapshot, as bench/snapshot does.
const settle = 2 * time.Second

// A capture opens pageURL with one tool and returns its snapshots, by file name.
type capture func(ctx context.Context, pageURL, work string) (map[string]string, error)

var (
	bin    string
	chrome = browser.Find(browser.Config{})
)

func main() {
	out := flag.String("out", "bench/out", "output folder")
	toolsDir := flag.String("tools", "bench/out/tools", "folder the tools are installed into")
	only := flag.String("only", "", "tools, comma-separated (default: all)")
	camofoxURL := flag.String("camofox", "", "address of a running camofox-browser server, such as http://127.0.0.1:9377")

	flag.Parse()

	var err error
	if bin, err = kit.Install(*toolsDir, false); err != nil {
		log.Fatal(err)
	}

	captures := map[string]capture{
		"playwright-mcp": playwrightMCP, "playwright-cli": playwrightCLI, "devtools": devtools,
		"agent-browser": agentBrowser, "playwriter": playwriter,
	}
	if *camofoxURL != "" {
		captures["camofox"] = func(ctx context.Context, pageURL, _ string) (map[string]string, error) {
			return camofox(ctx, *camofoxURL, pageURL)
		}
	}

	var waitGroup sync.WaitGroup

	for name, take := range captures { // the tools at once, each through the pages in turn
		if *only != "" && !slices.Contains(strings.Split(*only, ","), name) {
			continue
		}

		waitGroup.Go(func() {
			for _, pageURL := range flag.Args() {
				work, _ := os.MkdirTemp("", "bf-compete-")
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				files, err := take(ctx, pageURL, work)

				cancel()
				os.RemoveAll(work)

				if err != nil {
					log.Printf("%s %s: %v", name, pageURL, err)
					continue
				}

				dir := filepath.Join(*out, kit.Slug(pageURL))
				os.MkdirAll(dir, 0o755)

				for file, text := range files {
					os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644)
				}

				log.Printf("%s %s: %d files", name, pageURL, len(files))
			}
		})
	}

	waitGroup.Wait()
}

// command runs one of the tools' commands in work and returns its standard output.
func command(ctx context.Context, work string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(bin, name), args...)

	cmd.Dir, cmd.Env = work, append(os.Environ(), env...)

	var stdout, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w %s", name, strings.Join(args, " "), err, stderr.String()[max(0, stderr.Len()-300):])
	}

	return stdout.String(), nil
}

// playwrightMCP is Playwright MCP's browser_snapshot, through its MCP server.
func playwrightMCP(ctx context.Context, pageURL, work string) (map[string]string, error) {
	cmd := exec.Command(filepath.Join(bin, "playwright-mcp"), "--headless", "--isolated", "--executable-path", chrome)
	cmd.Dir = work

	session, err := mcp.NewClient(&mcp.Implementation{Name: "bench", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, err
	}
	defer session.Close()

	if _, err := callTool(ctx, session, "browser_navigate", map[string]any{"url": pageURL}); err != nil {
		return nil, err
	}

	time.Sleep(settle)

	text, err := callTool(ctx, session, "browser_snapshot", map[string]any{})

	return map[string]string{"full-playwright-mcp.txt": text}, err
}

func callTool(ctx context.Context, session *mcp.ClientSession, name string, arguments map[string]any) (string, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		return "", err
	}

	var texts []string

	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			texts = append(texts, text.Text)
		}
	}

	if result.IsError {
		return "", fmt.Errorf("%s: %s", name, strings.Join(texts, "\n"))
	}

	return strings.Join(texts, "\n"), nil
}

// playwrightCLI is `playwright-cli snapshot`.
func playwrightCLI(ctx context.Context, pageURL, work string) (map[string]string, error) {
	config, _ := json.Marshal(map[string]any{"browser": map[string]any{"launchOptions": map[string]any{"executablePath": chrome, "headless": true}}})

	os.MkdirAll(filepath.Join(work, ".playwright"), 0o755)
	os.WriteFile(filepath.Join(work, ".playwright", "cli.config.json"), config, 0o644)

	defer command(context.Background(), work, nil, "playwright-cli", "close")

	if _, err := command(ctx, work, nil, "playwright-cli", "open", pageURL); err != nil {
		return nil, err
	}

	time.Sleep(settle)

	text, err := command(ctx, work, nil, "playwright-cli", "snapshot")

	return map[string]string{"full-playwright-cli.txt": text}, err
}

// devtools is `chrome-devtools take_snapshot`, the same text as Chrome DevTools MCP's take_snapshot.
func devtools(ctx context.Context, pageURL, work string) (map[string]string, error) {
	id := hexID()
	if _, err := command(ctx, work, nil, "chrome-devtools", "start", "--sessionId", id, "--headless", "--isolated", "--executablePath", chrome,
		"--usageStatistics=false", "--performanceCrux=false"); err != nil {
		return nil, err
	}

	defer command(context.Background(), work, nil, "chrome-devtools", "stop", "--sessionId", id)

	if _, err := command(ctx, work, nil, "chrome-devtools", "navigate_page", "1", "--type", "url", "--url", pageURL, "--sessionId", id); err != nil {
		return nil, err
	}

	time.Sleep(settle)

	text, err := command(ctx, work, nil, "chrome-devtools", "take_snapshot", "1", "--sessionId", id)

	return map[string]string{"full-devtools.txt": text}, err
}

// agentBrowser is `agent-browser snapshot`, and `snapshot -i` (interactive elements only).
func agentBrowser(ctx context.Context, pageURL, work string) (map[string]string, error) {
	env := []string{"AGENT_BROWSER_SESSION=bench-" + hexID(), "AGENT_BROWSER_EXECUTABLE_PATH=" + chrome}

	defer command(context.Background(), work, env, "agent-browser", "close")

	if _, err := command(ctx, work, env, "agent-browser", "open", pageURL); err != nil {
		return nil, err
	}

	time.Sleep(settle)

	full, err := command(ctx, work, env, "agent-browser", "snapshot")
	if err != nil {
		return nil, err
	}

	interactive, err := command(ctx, work, env, "agent-browser", "snapshot", "-i")

	return map[string]string{"full-agent-browser.txt": full, "full-agent-browser-i.txt": interactive}, err
}

var sessionCreated = regexp.MustCompile(`Session (\S+) created`)

// playwriter is Playwriter's snapshot(), on a headless Chrome it reaches directly over CDP (its
// extension needs a person to click it).
func playwriter(ctx context.Context, pageURL, work string) (map[string]string, error) {
	webSocket, stop, err := browser.Headless(chrome)
	if err != nil {
		return nil, err
	}
	defer stop()

	env := []string{"PLAYWRITER_TELEMETRY=0"}

	created, err := command(ctx, work, env, "playwriter", "session", "new", "--direct", webSocket)
	if err != nil {
		return nil, err
	}

	match := sessionCreated.FindStringSubmatch(created)
	if match == nil {
		return nil, fmt.Errorf("playwriter session new: %s", created)
	}

	defer command(context.Background(), work, env, "playwriter", "session", "delete", match[1])

	if _, err := command(ctx, work, env, "playwriter", "-s", match[1], "-e",
		fmt.Sprintf("state.page = await context.newPage(); await state.page.goto(%q)", pageURL)); err != nil {
		return nil, err
	}

	time.Sleep(settle)

	text, err := command(ctx, work, env, "playwriter", "-s", match[1], "-e", "console.log(await snapshot({ page: state.page }))")

	return map[string]string{"full-playwriter.txt": text}, err
}

// camofox is the snapshot camofox-browser's GET /tabs/:id/snapshot returns: its first window, which
// it cuts at 80,000 characters.
func camofox(ctx context.Context, server, pageURL string) (map[string]string, error) {
	user := "bench-" + hexID()

	var tab struct {
		TabID string `json:"tabId"`
		Error string `json:"error"`
	}
	if err := request(ctx, http.MethodPost, server+"/tabs", map[string]any{"userId": user, "sessionKey": "bench", "url": pageURL}, &tab); err != nil {
		return nil, err
	}

	if tab.TabID == "" {
		return nil, fmt.Errorf("camofox: %s", tab.Error)
	}

	defer request(context.Background(), http.MethodDelete, server+"/sessions/"+user, nil, nil)

	time.Sleep(settle)

	var snapshot struct {
		URL      string `json:"url"`
		Snapshot string `json:"snapshot"`
		Error    string `json:"error"`
	}
	if err := request(ctx, http.MethodGet, server+"/tabs/"+tab.TabID+"/snapshot?userId="+user, nil, &snapshot); err != nil {
		return nil, err
	}

	if snapshot.Error != "" {
		return nil, fmt.Errorf("camofox: %s", snapshot.Error)
	}

	return map[string]string{"full-camofox.txt": snapshot.URL + "\n" + snapshot.Snapshot}, nil
}

func request(ctx context.Context, method, address string, body, into any) error {
	httpRequest, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return err
	}

	if body != nil {
		data, _ := json.Marshal(body)
		httpRequest.Body = io.NopCloser(bytes.NewReader(data))
		httpRequest.Header.Set("Content-Type", "application/json")
	}

	response, err := http.DefaultClient.Do(httpRequest)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if into == nil {
		return nil
	}

	return json.NewDecoder(response.Body).Decode(into)
}

func hexID() string {
	id := make([]byte, 8)
	rand.Read(id)

	return hex.EncodeToString(id)
}
