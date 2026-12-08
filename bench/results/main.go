// Command results writes what a program typically returns (a list pulled from a page) as JSON, one
// file per page, for comparing result encodings (bench/README.md).
package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
)

var pages = map[string][2]string{
	"books":  {"https://books.toscrape.com/", `JSON.stringify([...document.querySelectorAll('article.product_pod')].map(a => ({title: a.querySelector('h3 a').title, price: a.querySelector('.price_color').innerText, rating: a.querySelector('.star-rating').classList[1], in_stock: /In stock/.test(a.innerText)})))`},
	"hn":     {"https://news.ycombinator.com/", `JSON.stringify([...document.querySelectorAll('tr.athing')].map(r => { const s = r.nextElementSibling; return {rank: +r.querySelector('.rank').innerText.replace('.', ''), title: r.querySelector('.titleline a').innerText, site: r.querySelector('.sitestr')?.innerText || '', points: parseInt(s.querySelector('.score')?.innerText) || 0, user: s.querySelector('.hnuser')?.innerText || '', comments: parseInt([...s.querySelectorAll('a')].pop().innerText) || 0}; }))`},
	"cities": {"https://en.wikipedia.org/wiki/List_of_largest_cities", `JSON.stringify([...document.querySelector('table.wikitable').tBodies[0].rows].filter(r => r.cells.length > 6).slice(0, 40).map(r => ({city: r.cells[0].innerText.trim(), country: r.cells[1].innerText.trim(), city_pop: r.cells[2].innerText.trim(), urban_pop: r.cells[6]?.innerText.trim() || ''})))`},
}

func main() {
	out := os.Args[1]
	executable := browser.Find(browser.Config{})

	for name, target := range pages {
		webSocket, stop, err := browser.Headless(context.Background(), executable, os.TempDir(), "bf-bench-")
		if err != nil {
			log.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)

		session, err := cdp.Open(ctx, webSocket, cdp.Front, &cdp.Tabs{})
		if err == nil {
			if err = session.Tab.Open(ctx, target[0]); err == nil {
				session.Tab.Settle(ctx, time.Second)

				var text string
				if err = session.Tab.Eval(ctx, target[1], &text); err == nil {
					var value any
					json.Unmarshal([]byte(text), &value)
					data, _ := json.Marshal(value)
					err = os.WriteFile(filepath.Join(out, name+".json"), data, 0o644)
				}
			}

			session.Close()
		}

		if err != nil {
			log.Printf("%s: %v", name, err)
		}

		cancel()
		stop()
	}
}
