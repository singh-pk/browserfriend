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
	exe := browser.Find(browser.Config{})
	for _, u := range flag.Args() { // a Chrome per page, so one page that crashes it costs only itself
		ws, stop, err := browser.Headless(context.Background(), exe, os.TempDir(), "bf-bench-")
		if err != nil {
			log.Fatal(err)
		}
		if err := load(ws, u, *out); err != nil {
			log.Printf("%s: %v", u, err)
		}
		stop()
	}
}

func load(ws, u, out string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s, err := cdp.Open(ctx, ws, cdp.Front, &cdp.Tabs{})
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Tab.Open(ctx, u); err != nil {
		return err
	}
	s.Tab.Settle(ctx, 1500*time.Millisecond)
	time.Sleep(2 * time.Second)
	dir := filepath.Join(out, slug(u))
	os.MkdirAll(dir, 0o755)
	for _, scope := range []string{"full", "view"} {
		sn, err := page.TakeSnapshot(ctx, s.Tab, scope == "full")
		if err != nil {
			return err
		}
		for name, text := range variants(sn) {
			os.WriteFile(filepath.Join(dir, scope+"-"+name+".txt"), []byte(text), 0o644)
		}
	}
	return nil
}

func slug(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	s := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(u), "-"), "-")
	return s[:min(40, len(s))]
}

// variants: A is the controls only, Ah with link targets; B the whole page with controls inline, Bh
// with link targets.
func variants(s page.Snapshot) map[string]string {
	var cs []page.Control
	for _, l := range s.Lines {
		for _, g := range l {
			if g.Control != nil {
				cs = append(cs, *g.Control)
			}
		}
	}
	noHref := make([]page.Control, len(cs))
	for i, c := range cs {
		c.Href = ""
		noHref[i] = c
	}
	head := s.Title + "\n" + s.URL + "\n"
	return map[string]string{
		"A-lines": head + lines(noHref), "A-json": head + jsonOf(noHref), "A-toon": head + toon(noHref, false), "A-yaml": head + yaml(noHref),
		"Ah-lines": head + lines(cs), "Ah-json": head + jsonOf(cs), "Ah-toon": head + toon(cs, true),
		"B-md": head + s.Text(false), "Bh-md": head + s.Text(true), "B-json": head + jsonOf(plainLines(s.Lines)),
	}
}

func q(s string) string { b, _ := json.Marshal(s); return string(b) }

func lines(cs []page.Control) string {
	var b strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&b, "%s %s %s", c.Ref, c.Role, q(c.Name))
		if c.Value != "" {
			fmt.Fprintf(&b, " = %s", q(c.Value))
		}
		if c.State != "" {
			fmt.Fprintf(&b, " [%s]", c.State)
		}
		if c.Href != "" {
			fmt.Fprintf(&b, " -> %s", c.Href)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) + "\n" }

// toon is TOON's tabular array form: field names once, then one comma-separated row per control,
// strings quoted only when TOON requires it.
func toon(cs []page.Control, href bool) string {
	f := "ref,role,name,value,state"
	if href {
		f += ",href"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "controls[%d]{%s}:\n", len(cs), f)
	for _, c := range cs {
		row := []string{c.Ref, c.Role, tv(c.Name), tv(c.Value), tv(c.State)}
		if href {
			row = append(row, tv(c.Href))
		}
		b.WriteString("  " + strings.Join(row, ",") + "\n")
	}
	return b.String()
}

var numLike = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][+-]?\d+)?$`)

func tv(s string) string {
	if s == "" || s != strings.TrimSpace(s) || strings.ContainsAny(s, ",:\"\\[]{}\n") || numLike.MatchString(s) ||
		s == "true" || s == "false" || s == "null" || strings.HasPrefix(s, "-") {
		return q(s)
	}
	return s
}

func yaml(cs []page.Control) string {
	var b strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&b, "- ref: %s\n  role: %s\n  name: %s\n", c.Ref, c.Role, q(c.Name))
		if c.Value != "" {
			fmt.Fprintf(&b, "  value: %s\n", q(c.Value))
		}
		if c.State != "" {
			fmt.Fprintf(&b, "  state: %s\n", c.State)
		}
	}
	return b.String()
}

func plainLines(ls [][]page.Part) [][]any {
	out := make([][]any, len(ls))
	for i, l := range ls {
		for _, g := range l {
			if g.Control != nil {
				out[i] = append(out[i], g.Control)
			} else {
				out[i] = append(out[i], g.Text)
			}
		}
	}
	return out
}
