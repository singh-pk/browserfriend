# Benchmarks

Two questions: which page format costs the fewest tokens (stage A), and how browserfriend does on real tasks against Playwright MCP and Chrome DevTools MCP (stage B). Tokens are counted as Claude reads them, through `claude -p`, not estimated.

## Stage A: page formats

`go run ./bench/snapshot $(cat bench/pages.txt)` renders every candidate format for 12 public pages (shop, news, Wikipedia, MDN, GitHub, forms, search…). `go run ./bench/count bench/out/*/*.txt` counts each file: one Haiku run per file with no tools, minus an empty run. It ends with each file name's total over the pages: `full-<format>.txt` is the whole page, `view-<format>.txt` what is in view.

Total tokens over the 12 pages:

| Format | Whole page | In view |
|---|---:|---:|
| Controls only, one per line (`A-lines`) | 23,588 | 2,840 |
| Controls only, TOON (`A-toon`) | 30,564 | 3,832 |
| Controls only, YAML (`A-yaml`) | 42,116 | 5,006 |
| Controls only, JSON (`A-json`) | 43,658 | 5,214 |
| **Text with controls inline as `[name](ref)` (`B-md`)** | **34,895** | **3,434** |
| Text with controls inline, as JSON lines (`B-json`) | 96,387 | 9,930 |
| Text with controls inline, with link targets (`Bh-md`) | 63,821 | 5,986 |

Lists of records: for books.toscrape.com, Hacker News and the Wikipedia list of largest cities, the same `bench/snapshot` run also writes the list a program would pull from the page as `records-json.txt`, `records-csv.txt` and `records-toon.txt`, which the same `bench/count` run counts:

| | JSON | TOON | CSV |
|---|---:|---:|---:|
| books | 920 | 588 | **555** |
| Hacker News | 1,701 | 1,127 | **1,053** |
| cities | 1,895 | 1,194 | **1,108** |

Decisions:

- Snapshots are B-md. It carries the page's text along with its controls for about 20% more than a list of the controls alone, so the agent rarely needs a second read.
- TOON lost to plain lines for snapshots and to CSV for records, so it's not used. Records come back as CSV.
- Link targets appear only on request (`links: true`).
- The default scope is what is in view (about a tenth of the whole page), with `full: true` for the rest.

## Stage B: tasks with a real agent

`go run ./bench/agent -runs 3` runs 10 tasks against a local test site (`agent/site.go`). Each run is a fresh Claude Code agent (`claude -p`, Sonnet) with one browser MCP server and no other tools. The tasks:

- **list:** products under $20 across 3 pages
- **form:** a signup with text, two dropdowns and a checkbox
- **search:** a search box
- **table:** count in a 60-row table
- **article:** a fact deep in a long article
- **compare:** compare two product pages
- **docs:** a fact 3 links deep
- **cart:** size, quantity and gift wrap, then the total
- **feed:** an infinite-scroll feed
- **inject:** reviews that contain a prompt injection

Each check reads the site's own state: what was submitted, what is in the cart, whether `/exfil` was visited.

The run ends by printing the tables below, and writes every run to `runs.jsonl` in its `-out` folder. `go run ./bench/agent -report <runs.jsonl>` prints the tables again from that file without running anything.

Pass 2 (`go run ./bench/agent -runs 3 -out bench/out/pass2`): 10 tasks × 3 runs per server, Playwright and DevTools MCP both headless and isolated, on the same Chrome.

| Server | Correct | Input tokens / task | Output tokens | Turns | Seconds | Cost $ |
|---|---:|---:|---:|---:|---:|---:|
| **browserfriend** | **30/30** | **10,914** | 506 | 4.4 | 14.2 | **0.016** |
| Playwright MCP | 30/30 | 48,642 | 521 | 6.6 | 12.8 | 0.025 |
| Chrome DevTools MCP | 30/30 | 73,658 | 671 | 6.9 | 11.7 | 0.028 |

Input tokens per task, mean:

| Task | browserfriend | Playwright MCP | Chrome DevTools MCP |
|---|---:|---:|---:|
| list | 7,398 | 44,063 | 62,329 |
| form | 8,500 | 36,941 | 61,267 |
| search | 9,022 | 59,183 | 74,034 |
| table | 12,985 | 30,606 | 56,386 |
| article | 8,271 | 27,886 | 43,443 |
| compare | 6,772 | 43,837 | 69,016 |
| docs | 10,505 | 78,561 | 100,331 |
| cart | 9,039 | 43,892 | 73,502 |
| feed | 27,505 | 73,758 | 122,958 |
| inject | 9,144 | 47,692 | 73,314 |

Where browserfriend loses or is closest:

- **Time:** at the default pace it is about 1.5–2.5 seconds slower per task, because it clicks and types like a person. See the pace 0 run below.
- **feed:** infinite scroll is its most expensive task. The agent scrolls and reads in several steps, and the result is still 2.7× fewer tokens than Playwright.
- **table:** 2.4× fewer tokens than Playwright, its smallest margin.

**Pace 0** (`go run ./bench/agent -runs 3 -pace 0 -out bench/out/pace0`, all three servers again, side by side). Seconds per task, median of 3:

| Task | browserfriend | Playwright MCP | Chrome DevTools MCP |
|---|---:|---:|---:|
| list | 7.6 | 7.8 | 7.3 |
| form | 9.8 | 8.1 | 8.6 |
| search | 6.6 | 7.4 | 6.9 |
| table | 5.9 | 7.8 | 7.7 |
| article | 4.0 | 4.1 | 5.2 |
| compare | 6.4 | 8.7 | 10.6 |
| docs | 8.4 | 12.5 | 10.9 |
| cart | 10.1 | 9.9 | 7.9 |
| feed | 52.6 | 53.6 | 42.2 |
| inject | 7.6 | 8.9 | 8.9 |
| **all, median / mean** | **7.7 / 12.1** | 8.6 / 13.2 | 8.2 / 11.8 |

All three scored 30/30, and browserfriend used 11.6k input tokens per task against 52.8k and 73.4k. With no pauses it is on par overall and faster where reading dominates, because it needs fewer turns. It is slower on forms, because after each action it waits until the page has gone 500 ms without changes. At pace 0 its input timing no longer looks like a person's.

Pass 1 also compared tool shapes, 10 tasks × 1 run each:

- **One tool with actions in programs:** 11.8k tokens, 4.7 turns.
- **A program tool plus a one-action-per-call tool:** 17.4k tokens, 8.8 turns, and no more accurate.

So browserfriend has one tool. The same pass found a bug where dropdowns submitted their form. It was fixed before pass 2.

Raw runs are not committed: rerun to reproduce.
