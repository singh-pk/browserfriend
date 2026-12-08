// Command snapshot renders candidate page snapshots for the token comparison (bench/README.md): it
// opens each URL in a throwaway headless Chrome, takes the snapshot in both scopes, and writes every
// shape and encoding to out/<page>/<variant>.txt.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/page"
)

func main() {
	out := flag.String("out", "bench/out", "output folder")

	flag.Parse()

	executable := browser.Find(browser.Config{})

	for _, pageURL := range flag.Args() { // a Chrome per page, so one page that crashes it costs only itself
		webSocket, stop, err := browser.Headless(context.Background(), executable, os.TempDir(), "bf-bench-")
		if err != nil {
			log.Fatal(err)
		}

		if err := load(webSocket, pageURL, *out); err != nil {
			log.Printf("%s: %v", pageURL, err)
		}

		stop()
	}
}

func load(webSocket, pageURL, out string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	session, err := cdp.Open(ctx, webSocket, cdp.Front, &cdp.Tabs{})
	if err != nil {
		return err
	}
	defer session.Close()

	if err := session.Tab.Open(ctx, pageURL); err != nil {
		return err
	}

	session.Tab.Settle(ctx, 1500*time.Millisecond)
	time.Sleep(2 * time.Second)

	dir := filepath.Join(out, slug(pageURL))
	os.MkdirAll(dir, 0o755)

	for _, scope := range []string{"full", "view"} {
		snapshot, err := page.TakeSnapshot(ctx, session.Tab, scope == "full")
		if err != nil {
			return err
		}

		for name, text := range variants(snapshot) {
			os.WriteFile(filepath.Join(dir, scope+"-"+name+".txt"), []byte(text), 0o644)
		}
	}

	return nil
}

func slug(pageURL string) string {
	pageURL = strings.TrimPrefix(strings.TrimPrefix(pageURL, "https://"), "http://")
	slug := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(pageURL), "-"), "-")

	return slug[:min(40, len(slug))]
}

// variants: A is the controls only, Ah with link targets; B the whole page with controls inline, Bh
// with link targets.
func variants(snapshot page.Snapshot) map[string]string {
	var controls []page.Control

	for _, line := range snapshot.Lines {
		for _, part := range line {
			if part.Control != nil {
				controls = append(controls, *part.Control)
			}
		}
	}

	noHref := make([]page.Control, len(controls))
	for i, control := range controls {
		control.Href = ""
		noHref[i] = control
	}

	head := snapshot.Title + "\n" + snapshot.URL + "\n"

	return map[string]string{
		"A-lines": head + lines(noHref), "A-json": head + jsonOf(noHref), "A-toon": head + toon(noHref, false), "A-yaml": head + yaml(noHref),
		"Ah-lines": head + lines(controls), "Ah-json": head + jsonOf(controls), "Ah-toon": head + toon(controls, true),
		"B-md": head + snapshot.Text(false), "Bh-md": head + snapshot.Text(true), "B-json": head + jsonOf(plainLines(snapshot.Lines)),
	}
}

func quote(text string) string { data, _ := json.Marshal(text); return string(data) }

func lines(controls []page.Control) string {
	var builder strings.Builder
	for _, control := range controls {
		fmt.Fprintf(&builder, "%s %s %s", control.Ref, control.Role, quote(control.Name))

		if control.Value != "" {
			fmt.Fprintf(&builder, " = %s", quote(control.Value))
		}

		if control.State != "" {
			fmt.Fprintf(&builder, " [%s]", control.State)
		}

		if control.Href != "" {
			fmt.Fprintf(&builder, " -> %s", control.Href)
		}

		builder.WriteByte('\n')
	}

	return builder.String()
}

func jsonOf(value any) string { data, _ := json.Marshal(value); return string(data) + "\n" }

// toon is TOON's tabular array form: field names once, then one comma-separated row per control,
// strings quoted only when TOON requires it.
func toon(controls []page.Control, href bool) string {
	fields := "ref,role,name,value,state"
	if href {
		fields += ",href"
	}

	var builder strings.Builder
	fmt.Fprintf(&builder, "controls[%d]{%s}:\n", len(controls), fields)

	for _, control := range controls {
		row := []string{control.Ref, control.Role, toonValue(control.Name), toonValue(control.Value), toonValue(control.State)}
		if href {
			row = append(row, toonValue(control.Href))
		}

		builder.WriteString("  " + strings.Join(row, ",") + "\n")
	}

	return builder.String()
}

var numberLike = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][+-]?\d+)?$`)

func toonValue(text string) string {
	if text == "" || text != strings.TrimSpace(text) || strings.ContainsAny(text, ",:\"\\[]{}\n") || numberLike.MatchString(text) ||
		text == "true" || text == "false" || text == "null" || strings.HasPrefix(text, "-") {
		return quote(text)
	}

	return text
}

func yaml(controls []page.Control) string {
	var builder strings.Builder
	for _, control := range controls {
		fmt.Fprintf(&builder, "- ref: %s\n  role: %s\n  name: %s\n", control.Ref, control.Role, quote(control.Name))

		if control.Value != "" {
			fmt.Fprintf(&builder, "  value: %s\n", quote(control.Value))
		}

		if control.State != "" {
			fmt.Fprintf(&builder, "  state: %s\n", control.State)
		}
	}

	return builder.String()
}

func plainLines(snapshotLines [][]page.Part) [][]any {
	out := make([][]any, len(snapshotLines))
	for i, line := range snapshotLines {
		for _, part := range line {
			if part.Control != nil {
				out[i] = append(out[i], part.Control)
			} else {
				out[i] = append(out[i], part.Text)
			}
		}
	}

	return out
}
