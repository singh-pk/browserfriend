// Command count counts the tokens of each file given, as Claude reads them: one `claude -p` run per file
// (Haiku, no tools, no settings), minus the same run on an empty prompt. It prints CSV: file,tokens, then
// a table of the totals of the files that share a name across folders (bench/README.md's stage A table).
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

func main() {
	base := total(".")
	files := os.Args[1:]
	counts := make([]int, len(files))

	var waitGroup sync.WaitGroup

	limit := make(chan struct{}, 8)

	for i, file := range files {
		waitGroup.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()

			data, err := os.ReadFile(file)
			if err != nil {
				log.Fatal(err)
			}

			counts[i] = total(string(data)) - base
		})
	}

	waitGroup.Wait()

	totals := map[string]int{}

	for i, file := range files {
		fmt.Printf("%s,%d\n", file, counts[i])
		totals[filepath.Base(file)] += counts[i]
	}

	fmt.Print("\n| File | Tokens, all pages |\n|---|---:|\n")

	for _, name := range slices.Sorted(maps.Keys(totals)) {
		fmt.Printf("| %s | %d |\n", name, totals[name])
	}
}

// total is the input tokens of one run on prompt, cached or not.
func total(prompt string) int {
	cmd := exec.Command("claude", "-p", "--model", "haiku", "--output-format", "json", "--tools", "",
		"--system-prompt", "Reply ok.", "--setting-sources", "", "--strict-mcp-config", "--no-session-persistence")
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Stderr = os.Stderr

	out, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}

	var result struct {
		Usage struct {
			Input       int `json:"input_tokens"`
			CacheCreate int `json:"cache_creation_input_tokens"`
			CacheRead   int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		log.Fatal(err)
	}

	return result.Usage.Input + result.Usage.CacheCreate + result.Usage.CacheRead
}
