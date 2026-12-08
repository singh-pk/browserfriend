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
	"strings"
	"sync"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/internal/server"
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
	report := flag.String("report", "", "print the tables for the runs in this runs.jsonl, and run nothing")

	flag.Parse()

	if *report != "" {
		data, err := os.ReadFile(*report)
		if err != nil {
			log.Fatal(err)
		}

		var all []result

		for line := range strings.Lines(string(data)) {
			var outcome result
			if err := json.Unmarshal([]byte(line), &outcome); err != nil {
				log.Fatal(err)
			}

			all = append(all, outcome)
		}

		summary(all, strings.Split(*configs, ","))

		return
	}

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

	runsFile, err := os.OpenFile(filepath.Join(*out, "runs.jsonl"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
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

	summary(all, strings.Split(*configs, ","))
}

// mcpConfig is the MCP configuration for one run, keyed by server name.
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
		server.CloseBrowser(home)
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
		outcome.Why = fmt.Sprintf("claude: %v %v %s", err, decodeErr, stderr.String()[max(0, stderr.Len()-300):])
		return outcome
	}

	outcome.Answer, outcome.Turns, outcome.Cost = out.Result, out.Turns, out.Cost
	outcome.InputTokens, outcome.OutputTokens = out.Usage.InputTokens+out.Usage.CacheCreationTokens+out.Usage.CacheReadTokens, out.Usage.OutputTokens
	outcome.OK, outcome.Why = task.Check(out.Result, testSite)

	return outcome
}

// titles name the configurations in the tables.
var titles = map[string]string{"browserfriend": "browserfriend", "playwright": "Playwright MCP", "devtools": "Chrome DevTools MCP"}

// summary prints the tables in bench/README.md for the runs: means per configuration, then per task the
// mean input tokens and the median seconds, configurations in the order given.
func summary(all []result, configs []string) {
	byConfig := map[string][]result{}
	byTask := map[[2]string][]result{}

	for _, outcome := range all {
		byConfig[outcome.Config] = append(byConfig[outcome.Config], outcome)
		byTask[[2]string{outcome.Task, outcome.Config}] = append(byTask[[2]string{outcome.Task, outcome.Config}], outcome)
	}

	fmt.Print("\n| Server | Correct | Input tokens / task | Output tokens | Turns | Seconds | Cost $ |\n|---|---:|---:|---:|---:|---:|---:|\n")

	for _, config := range configs {
		runs := byConfig[config]
		correct := 0

		for _, outcome := range runs {
			if outcome.OK {
				correct++
			}
		}

		fmt.Printf("| %s | %d/%d | %s | %.0f | %.1f | %.1f | %.3f |\n", titles[config], correct, len(runs), thousands(mean(runs, inputTokens)),
			mean(runs, func(outcome result) float64 { return float64(outcome.OutputTokens) }),
			mean(runs, func(outcome result) float64 { return float64(outcome.Turns) }), mean(runs, seconds),
			mean(runs, func(outcome result) float64 { return outcome.Cost }))
	}

	header := "| Task |"
	for _, config := range configs {
		header += " " + titles[config] + " |"
	}

	header += "\n|---|" + strings.Repeat("---:|", len(configs)) + "\n"

	for _, table := range []struct {
		title string
		cell  func(runs []result) string
	}{
		{"Input tokens per task, mean", func(runs []result) string { return thousands(mean(runs, inputTokens)) }},
		{"Seconds per task, median", func(runs []result) string { return fmt.Sprintf("%.1f", median(runs, seconds)) }},
	} {
		fmt.Printf("\n%s:\n\n%s", table.title, header)

		for _, task := range tasks {
			if _, ok := byTask[[2]string{task.Name, configs[0]}]; !ok {
				continue
			}

			fmt.Printf("| %s |", task.Name)

			for _, config := range configs {
				fmt.Printf(" %s |", table.cell(byTask[[2]string{task.Name, config}]))
			}

			fmt.Println()
		}
	}

	fmt.Print("| **all, median / mean** |")

	for _, config := range configs {
		fmt.Printf(" %.1f / %.1f |", median(byConfig[config], seconds), mean(byConfig[config], seconds))
	}

	fmt.Println()
}

func inputTokens(outcome result) float64 { return float64(outcome.InputTokens) }

func seconds(outcome result) float64 { return outcome.Seconds }

func mean(runs []result, value func(result) float64) float64 {
	total := 0.0
	for _, outcome := range runs {
		total += value(outcome)
	}

	return total / float64(max(1, len(runs)))
}

func median(runs []result, value func(result) float64) float64 {
	values := make([]float64, len(runs))
	for i, outcome := range runs {
		values[i] = value(outcome)
	}

	slices.Sort(values)

	if len(values) == 0 {
		return 0
	}

	middle := len(values) / 2
	if len(values)%2 == 0 {
		return (values[middle-1] + values[middle]) / 2
	}

	return values[middle]
}

// thousands writes a whole number with commas, as the README's tables do.
func thousands(value float64) string {
	digits := fmt.Sprintf("%.0f", value)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}

	return digits
}
