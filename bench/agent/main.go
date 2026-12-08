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
	par := flag.Int("parallel", 3, "runs at once")
	model := flag.String("model", "sonnet", "model")
	out := flag.String("out", "bench/out/agent", "output folder")
	pace := flag.Float64("pace", 1, "browserfriend's timing.pace (0: no humanized pauses)")
	flag.Parse()
	os.MkdirAll(*out, 0o755)
	bin, err := filepath.Abs(filepath.Join(*out, "browserfriend"))
	if err != nil {
		log.Fatal(err)
	}
	if b, err := exec.Command("go", "build", "-o", bin, "./cmd/browserfriend").CombinedOutput(); err != nil {
		log.Fatalf("build: %v %s", err, b)
	}
	headless := filepath.Join(*out, "chrome-headless")
	os.WriteFile(headless, []byte("#!/bin/sh\nexec "+fmt.Sprintf("%q", browser.Find(browser.Config{}))+" --headless=new \"$@\"\n"), 0o755)
	headless, _ = filepath.Abs(headless)

	type job struct {
		config string
		t      task
		run    int
	}
	var jobs []job
	for r := 1; r <= *runs; r++ {
		for _, t := range tasks {
			if *only != "" && !slices.Contains(strings.Split(*only, ","), t.Name) {
				continue
			}
			for _, c := range strings.Split(*configs, ",") {
				jobs = append(jobs, job{c, t, r})
			}
		}
	}
	f, err := os.OpenFile(filepath.Join(*out, "runs.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	var (
		mu  sync.Mutex
		all []result
		wg  sync.WaitGroup
		sem = make(chan struct{}, *par)
	)
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			r := runOne(j.config, j.t, j.run, *model, bin, headless, *pace)
			b, _ := json.Marshal(r)
			mu.Lock()
			f.Write(append(b, '\n'))
			all = append(all, r)
			mu.Unlock()
			log.Printf("%-14s %-10s run %d: ok=%v in=%d out=%d turns=%d %.0fs %s", r.Config, r.Task, r.Run, r.OK, r.InputTokens, r.OutputTokens, r.Turns, r.Seconds, r.Why)
		}()
	}
	wg.Wait()
	summary(all)
}

// mcpConfig is the MCP configuration for one run, and the tool name prefix its server's tools get.
func mcpConfig(config, home, bin, headless string, pace float64) (map[string]any, error) {
	switch config {
	case "playwright":
		return map[string]any{"pw": map[string]any{"command": "npx", "args": []string{"-y", "@playwright/mcp@latest", "--headless", "--isolated", "--executable-path", browser.Find(browser.Config{})}}}, nil
	case "devtools":
		return map[string]any{"cd": map[string]any{"command": "npx", "args": []string{"-y", "chrome-devtools-mcp@latest", "--headless", "--isolated", "--executablePath", browser.Find(browser.Config{})}}}, nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	set, _ := json.Marshal(map[string]any{"browser": map[string]any{"port": port, "executable": headless}, "timing": map[string]any{"pace": pace}})
	if err := os.WriteFile(filepath.Join(home, "settings.json"), set, 0o600); err != nil {
		return nil, err
	}
	return map[string]any{"bf": map[string]any{"command": bin, "args": []string{"--home", home}}}, nil
}

func runOne(config string, t task, run int, model, bin, headless string, pace float64) result {
	r := result{Config: config, Task: t.Name, Run: run}
	st := newSite()
	srv := httptest.NewServer(st)
	defer srv.Close()
	home, _ := os.MkdirTemp("", "bf-agent-")
	defer os.RemoveAll(home)
	servers, err := mcpConfig(config, home, bin, headless, pace)
	if err != nil {
		r.Why = err.Error()
		return r
	}
	cfg := filepath.Join(home, "mcp.json")
	b, _ := json.Marshal(map[string]any{"mcpServers": servers})
	os.WriteFile(cfg, b, 0o600)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "-p", strings.ReplaceAll(t.Prompt, "{site}", srv.URL), "--model", model,
		"--output-format", "json", "--mcp-config", cfg, "--strict-mcp-config", "--tools", "", "--permission-mode", "bypassPermissions",
		"--setting-sources", "", "--no-session-persistence", "--system-prompt", system, "--max-turns", "60")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	err = cmd.Run()
	r.Seconds = time.Since(start).Seconds()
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
	if jerr := json.Unmarshal(stdout.Bytes(), &out); jerr != nil {
		r.Why = fmt.Sprintf("claude: %v %v %s", err, jerr, tail(stderr.String()))
		return r
	}
	r.Answer, r.Turns, r.Cost = out.Result, out.Turns, out.Cost
	r.InputTokens, r.OutputTokens = out.Usage.InputTokens+out.Usage.CacheCreationTokens+out.Usage.CacheReadTokens, out.Usage.OutputTokens
	r.OK, r.Why = t.Check(out.Result, st)
	return r
}

func portOf(home string) int {
	var s struct {
		Browser struct{ Port int } `json:"browser"`
	}
	b, _ := os.ReadFile(filepath.Join(home, "settings.json"))
	json.Unmarshal(b, &s)
	return s.Browser.Port
}

func tail(s string) string { return s[max(0, len(s)-300):] }

func summary(all []result) {
	type agg struct {
		n, ok, in, out, turns int
		sec, cost             float64
	}
	by := map[string]*agg{}
	for _, r := range all {
		a := by[r.Config]
		if a == nil {
			a = &agg{}
			by[r.Config] = a
		}
		a.n++
		if r.OK {
			a.ok++
		}
		a.in += r.InputTokens
		a.out += r.OutputTokens
		a.turns += r.Turns
		a.sec += r.Seconds
		a.cost += r.Cost
	}
	var names []string
	for n := range by {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Printf("\n%-14s %7s %12s %10s %8s %8s %8s\n", "config", "correct", "input tok", "output tok", "turns", "seconds", "cost $")
	for _, n := range names {
		a := by[n]
		d := float64(a.n)
		fmt.Printf("%-14s %3d/%-3d %12.0f %10.0f %8.1f %8.0f %8.3f\n", n, a.ok, a.n, float64(a.in)/d, float64(a.out)/d, float64(a.turns)/d, a.sec/d, a.cost/d)
	}
}
