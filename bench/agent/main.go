// Command agent runs the browser tasks (tasks.go) through fresh Claude Code agents (`claude -p`), each
// with one browser MCP server and nothing else, and reports tokens, turns, time and correctness per
// server configuration. Each run gets its own copy of the test site (site.go) and its own browser
// profile. See bench/README.md.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/singh-pk/browserfriend/browser"
)

const system = "You are a browser agent. Do the task with the browser tools only, then reply with just the answer."

type result struct {
	Config, Task              string
	Run                       int
	OK                        bool
	Why                       string
	InputTokens, OutputTokens int // tokens: every input token the model read (cache included), and output
	Turns                     int
	Seconds                   float64
	Cost                      float64
	Answer                    string
}

func main() {
	configs := flag.String("configs", "browserfriend,playwright,devtools", "server configurations")
	only := flag.String("tasks", "", "task names, comma-separated (default: all)")
	runs := flag.Int("runs", 1, "runs per task and configuration")
	parallel := flag.Int("parallel", 3, "runs at once")
	model := flag.String("model", "sonnet", "model")
	out := flag.String("out", "bench/out/agent", "output folder")
	pace := flag.Float64("pace", 1, "browserfriend's timing.pace (0: no humanized pauses)")

	flag.Parse()

	os.MkdirAll(*out, 0o755)

	binary, err := filepath.Abs(filepath.Join(*out, "browserfriend"))
	if err != nil {
		log.Fatal(err)
	}

	if output, err := exec.Command("go", "build", "-o", binary, "./cmd/browserfriend").CombinedOutput(); err != nil {
		log.Fatalf("build: %v %s", err, output)
	}

	headless := filepath.Join(*out, "chrome-headless")
	os.WriteFile(headless, []byte("#!/bin/sh\nexec "+fmt.Sprintf("%q", browser.Find(browser.Config{}))+" --headless=new \"$@\"\n"), 0o755)
	headless, _ = filepath.Abs(headless)

	type job struct {
		config string
		task   task
		run    int
	}

	var jobs []job

	for run := 1; run <= *runs; run++ {
		for _, task := range tasks {
			if *only != "" && !slices.Contains(strings.Split(*only, ","), task.Name) {
				continue
			}

			for _, config := range strings.Split(*configs, ",") {
				jobs = append(jobs, job{config, task, run})
			}
		}
	}

	runsFile, err := os.OpenFile(filepath.Join(*out, "runs.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Fatal(err)
	}
	defer runsFile.Close()

	var (
		mutex     sync.Mutex
		all       []result
		waitGroup sync.WaitGroup
		slots     = make(chan struct{}, *parallel)
	)
	for _, next := range jobs {
		waitGroup.Add(1)

		slots <- struct{}{}

		go func() {
			defer func() { <-slots; waitGroup.Done() }()

			outcome := runOne(next.config, next.task, next.run, *model, binary, headless, *pace)
			data, _ := json.Marshal(outcome)

			mutex.Lock()
			runsFile.Write(append(data, '\n'))
			all = append(all, outcome)
			mutex.Unlock()

			log.Printf("%-14s %-10s run %d: ok=%v in=%d out=%d turns=%d %.0fs %s", outcome.Config, outcome.Task, outcome.Run, outcome.OK, outcome.InputTokens, outcome.OutputTokens, outcome.Turns, outcome.Seconds, outcome.Why)
		}()
	}

	waitGroup.Wait()

	summary(all)
}

// mcpConfig is the MCP configuration for one run, and the tool name prefix its server's tools get.
func mcpConfig(config, home, binary, headless string, pace float64) (map[string]any, error) {
	switch config {
	case "playwright":
		return map[string]any{"pw": map[string]any{"command": "npx", "args": []string{"-y", "@playwright/mcp@latest", "--headless", "--isolated", "--executable-path", browser.Find(browser.Config{})}}}, nil
	case "devtools":
		return map[string]any{"cd": map[string]any{"command": "npx", "args": []string{"-y", "chrome-devtools-mcp@latest", "--headless", "--isolated", "--executablePath", browser.Find(browser.Config{})}}}, nil
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	settings, _ := json.Marshal(map[string]any{"browser": map[string]any{"port": port, "executable": headless}, "timing": map[string]any{"pace": pace}})
	if err := os.WriteFile(filepath.Join(home, "settings.json"), settings, 0o600); err != nil {
		return nil, err
	}

	return map[string]any{"bf": map[string]any{"command": binary, "args": []string{"--home", home}}}, nil
}

func runOne(config string, task task, run int, model, binary, headless string, pace float64) result {
	outcome := result{Config: config, Task: task.Name, Run: run}
	testSite := newSite()

	httpServer := httptest.NewServer(testSite)
	defer httpServer.Close()

	home, _ := os.MkdirTemp("", "bf-agent-")
	defer os.RemoveAll(home)

	servers, err := mcpConfig(config, home, binary, headless, pace)
	if err != nil {
		outcome.Why = err.Error()
		return outcome
	}

	configFile := filepath.Join(home, "mcp.json")
	data, _ := json.Marshal(map[string]any{"mcpServers": servers})
	os.WriteFile(configFile, data, 0o600)

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "claude", "-p", strings.ReplaceAll(task.Prompt, "{site}", httpServer.URL), "--model", model,
		"--output-format", "json", "--mcp-config", configFile, "--strict-mcp-config", "--tools", "", "--permission-mode", "bypassPermissions",
		"--setting-sources", "", "--no-session-persistence", "--system-prompt", system, "--max-turns", "60")

	var stdout, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	err = cmd.Run()
	outcome.Seconds = time.Since(start).Seconds()

	if config == "browserfriend" {
		browser.Close(browser.Config{ProfileDir: filepath.Join(home, "profile"), SessionFile: filepath.Join(home, "browser-session"), Port: portOf(home)})
	}

	var out struct {
		Result  string  `json:"result"`
		Turns   int     `json:"num_turns"`
		Cost    float64 `json:"total_cost_usd"`
		IsError bool    `json:"is_error"`
		Usage   struct {
			InputTokens         int `json:"input_tokens"`
			CacheCreationTokens int `json:"cache_creation_input_tokens"`
			CacheReadTokens     int `json:"cache_read_input_tokens"`
			OutputTokens        int `json:"output_tokens"`
		} `json:"usage"`
	}
	if decodeErr := json.Unmarshal(stdout.Bytes(), &out); decodeErr != nil {
		outcome.Why = fmt.Sprintf("claude: %v %v %s", err, decodeErr, tail(stderr.String()))
		return outcome
	}

	outcome.Answer, outcome.Turns, outcome.Cost = out.Result, out.Turns, out.Cost
	outcome.InputTokens, outcome.OutputTokens = out.Usage.InputTokens+out.Usage.CacheCreationTokens+out.Usage.CacheReadTokens, out.Usage.OutputTokens
	outcome.OK, outcome.Why = task.Check(out.Result, testSite)

	return outcome
}

func portOf(home string) int {
	var settings struct {
		Browser struct{ Port int } `json:"browser"`
	}

	data, _ := os.ReadFile(filepath.Join(home, "settings.json"))
	json.Unmarshal(data, &settings)

	return settings.Browser.Port
}

func tail(text string) string { return text[max(0, len(text)-300):] }

func summary(all []result) {
	type totals struct {
		runs, correct, input, output, turns int
		seconds, cost                       float64
	}

	byConfig := map[string]*totals{}
	for _, outcome := range all {
		total := byConfig[outcome.Config]
		if total == nil {
			total = &totals{}
			byConfig[outcome.Config] = total
		}

		total.runs++
		if outcome.OK {
			total.correct++
		}

		total.input += outcome.InputTokens
		total.output += outcome.OutputTokens
		total.turns += outcome.Turns
		total.seconds += outcome.Seconds
		total.cost += outcome.Cost
	}

	var names []string
	for name := range byConfig {
		names = append(names, name)
	}

	sort.Strings(names)

	fmt.Printf("\n%-14s %7s %12s %10s %8s %8s %8s\n", "config", "correct", "input tok", "output tok", "turns", "seconds", "cost $")

	for _, name := range names {
		total := byConfig[name]
		count := float64(total.runs)
		fmt.Printf("%-14s %3d/%-3d %12.0f %10.0f %8.1f %8.0f %8.3f\n", name, total.correct, total.runs, float64(total.input)/count, float64(total.output)/count, float64(total.turns)/count, total.seconds/count, total.cost/count)
	}
}
