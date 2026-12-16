// Command snapshot renders candidate page snapshots for the token comparison (bench/README.md): it
// opens each URL in a throwaway headless Chrome, takes the snapshot in both scopes, and writes every
// shape and encoding to out/<page>/<variant>.txt, and the page's HTML (the DOM as rendered) to
// out/<page>/full-html.txt. For the pages in records, it also writes the list a
// program would pull from the page as JSON, CSV and TOON: out/<page>/records-<encoding>.txt.
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/bench/kit"
	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/mcptool"
	"github.com/singh-pk/browserfriend/page"
)

// records are the extraction scripts for the pages whose lists are compared, by URL.
var records = map[string]string{
	"https://books.toscrape.com/":                          `JSON.stringify([...document.querySelectorAll('article.product_pod')].map(a => ({title: a.querySelector('h3 a').title, price: a.querySelector('.price_color').innerText, rating: a.querySelector('.star-rating').classList[1], in_stock: /In stock/.test(a.innerText)})))`,
	"https://news.ycombinator.com/":                        `JSON.stringify([...document.querySelectorAll('tr.athing')].map(r => { const s = r.nextElementSibling; return {rank: +r.querySelector('.rank').innerText.replace('.', ''), title: r.querySelector('.titleline a').innerText, site: r.querySelector('.sitestr')?.innerText || '', points: parseInt(s.querySelector('.score')?.innerText) || 0, user: s.querySelector('.hnuser')?.innerText || '', comments: parseInt([...s.querySelectorAll('a')].pop().innerText) || 0}; }))`,
	"https://en.wikipedia.org/wiki/List_of_largest_cities": `JSON.stringify([...document.querySelector('table.wikitable').tBodies[0].rows].filter(r => r.cells.length > 6).slice(0, 40).map(r => ({city: r.cells[0].innerText.trim(), country: r.cells[1].innerText.trim(), city_pop: r.cells[2].innerText.trim(), urban_pop: r.cells[6]?.innerText.trim() || ''})))`,
}

func main() {
	out := flag.String("out", "bench/out", "output folder")

	flag.Parse()

	executable := browser.Find(browser.Config{})

	for _, pageURL := range flag.Args() { // a Chrome per page, so one page that crashes it costs only itself
		webSocket, stop, err := browser.Headless(executable)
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

	dir := filepath.Join(out, kit.Slug(pageURL))
	os.MkdirAll(dir, 0o755)

	var html string
	if err := session.Tab.Eval(ctx, "document.documentElement.outerHTML", &html); err != nil {
		return err
	}

	os.WriteFile(filepath.Join(dir, "full-html.txt"), []byte(html), 0o644)

	if script, ok := records[pageURL]; ok {
		if err := writeRecords(ctx, session.Tab, script, dir); err != nil {
			return err
		}
	}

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

// writeRecords runs script, which returns a JSON list of flat records, and writes the list in each
// encoding.
func writeRecords(ctx context.Context, tab *cdp.Tab, script, dir string) error {
	var text string
	if err := tab.Eval(ctx, script, &text); err != nil {
		return err
	}

	csvText, ok := mcptool.Table(json.RawMessage(text))
	if !ok {
		return fmt.Errorf("records: not a list of flat records: %.200s", text)
	}

	keys, _ := csv.NewReader(strings.NewReader(csvText)).Read()

	var list []map[string]any

	json.Unmarshal([]byte(text), &list)

	rows := make([][]any, len(list))
	for i, record := range list {
		for _, key := range keys {
			rows[i] = append(rows[i], record[key])
		}
	}

	for name, encoded := range map[string]string{"json": text + "\n", "csv": csvText, "toon": toon("records", keys, rows)} {
		os.WriteFile(filepath.Join(dir, "records-"+name+".txt"), []byte(encoded), 0o644)
	}

	return nil
}

// variants: A is the controls only; B the whole page with controls inline, Bh with link targets.
func variants(snapshot page.Snapshot) map[string]string {
	var (
		controls []page.Control
		rows     [][]any
	)

	for _, line := range snapshot.Lines {
		for _, part := range line {
			if part.Control != nil {
				control := *part.Control
				control.Href = ""
				controls = append(controls, control)
				rows = append(rows, []any{control.Ref, control.Role, control.Name, control.Value, control.State})
			}
		}
	}

	head := snapshot.Title + "\n" + snapshot.URL + "\n"

	return map[string]string{
		"A-lines": head + lines(controls), "A-json": head + jsonOf(controls), "A-yaml": head + yaml(controls),
		"A-toon": head + toon("controls", []string{"ref", "role", "name", "value", "state"}, rows),
		"B-md":   head + snapshot.Text(false), "Bh-md": head + snapshot.Text(true), "B-json": head + jsonOf(plainLines(snapshot.Lines)),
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

		builder.WriteByte('\n')
	}

	return builder.String()
}

func jsonOf(value any) string { data, _ := json.Marshal(value); return string(data) + "\n" }

// toon is TOON's tabular array form: field names once, then one comma-separated row per item, strings
// quoted only when TOON requires it.
func toon(name string, fields []string, rows [][]any) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "%s[%d]{%s}:\n", name, len(rows), strings.Join(fields, ","))

	for _, row := range rows {
		values := make([]string, len(row))
		for i, value := range row {
			values[i] = toonValue(value)
		}

		builder.WriteString("  " + strings.Join(values, ",") + "\n")
	}

	return builder.String()
}

var numberLike = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][+-]?\d+)?$`)

// toonValue is a string, quoted when TOON requires it, or a number, boolean or null as JSON has it.
func toonValue(value any) string {
	text, ok := value.(string)
	if !ok {
		return strings.TrimSuffix(jsonOf(value), "\n")
	}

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
