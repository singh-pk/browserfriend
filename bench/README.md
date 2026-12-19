# Benchmarks

Two questions: which page format costs the fewest tokens (stage A), and how browserfriend does on real tasks against the other browser tools for agents, as MCP servers and as CLIs with skills (stage B). Tokens are counted as Claude reads them, through `claude -p`, not estimated.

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

- Snapshots are B-md. It carries the page's text along with its controls for about 20% more than a list of the controls alone in view (about 50% more for a whole page), so the agent rarely needs a second read.
- TOON lost to plain lines for snapshots and to CSV for records, so it's not used. Records come back as CSV.
- Link targets appear only on request (`links: true`).
- The default scope is what is in view (about a tenth of the whole page), with `full: true` for the rest.

### Against other tools' snapshots

`go run ./bench/compete $(cat bench/pages.txt)` writes each other tool's snapshot of the same pages as the agent would read it, from its own CLI or MCP server, each on its own headless Chrome: `full-playwright-mcp.txt` (`browser_snapshot`), `full-playwright-cli.txt` (`playwright-cli snapshot`), `full-devtools.txt` (`chrome-devtools take_snapshot`, the same text as Chrome DevTools MCP's `take_snapshot`), `full-agent-browser.txt` and `full-agent-browser-i.txt` (`agent-browser snapshot` and `snapshot -i`), and `full-playwriter.txt` (Playwriter's `snapshot()`). The tools are installed at pinned versions into `bench/out/tools` (`bench/kit`). `bench/snapshot` also writes the page's HTML (the rendered DOM) as `full-html.txt`; `bench/count` counts a file too big for one run in parts.

camofox-browser is a server of its own: install `@askjo/camofox-browser@1.19.0` into a folder of its own with `playwright-core` overridden to 1.62.1 (its lockfile's version; the newer one its `^1.58.0` range resolves to can't open a tab in its Camoufox build), start `server.js` with `CAMOFOX_CRASH_REPORT_ENABLED=false`, and pass `-camofox http://127.0.0.1:9377`. It reads the `snapshot` of `GET /tabs/:id/snapshot`.

Total tokens, the 10 pages that every tool loaded the same (December 2026). Stack Overflow showed its Cloudflare check to every tool but Playwright MCP, and DuckDuckGo its bot check to every tool but camofox, so those two are left out:

| Tool, version | Whole page | In view |
|---|---:|---:|
| **browserfriend (`B-md`)** | **47,503** | **7,531** |
| Playwright MCP 0.0.87 / playwright-cli 0.1.26 (`snapshot`) | 275,607 | — |
| Chrome DevTools MCP / CLI 1.16.0 (`take_snapshot`) | 253,550 | — |
| agent-browser 0.45.0 (`snapshot`) | 189,516 | — |
| agent-browser 0.45.0 (`snapshot -i`, controls only) | 112,621 | — |
| camofox-browser 1.19.0 (cut at 80,000 characters) | 126,017 | — |
| Playwriter 0.15.1 (`snapshot()`, cut at about 10,000 characters by its CLI) | 28,504 | — |
| The page's HTML | 1,255,657 | — |

None of the others has an in-view scope: a snapshot is the whole page (agent-browser can scope one to a CSS selector). Playwright's two give the same text. Per page:

| Page | bf in view | bf whole | Playwright | DevTools | agent-browser | `-i` | Playwriter | camofox | HTML |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| books | 482 | 1,865 | 11,871 | 8,964 | 8,484 | 3,925 | 3,127 | 7,337 | 15,106 |
| MDN | 916 | 8,456 | 57,625 | 45,854 | 33,502 | 15,004 | 3,188 | 33,673 | 43,912 |
| largest cities | 902 | 23,277 | 134,974 | 136,295 | 99,256 | 61,048 | 3,236 | 31,688 | 656,663 |
| Wikipedia: Token | 641 | 1,691 | 8,018 | 6,986 | 5,319 | 2,156 | 3,343 | 6,046 | 119,002 |
| GitHub | 1,158 | 2,541 | 12,477 | 16,105 | 8,259 | 6,012 | 2,534 | 9,444 | 151,768 |
| httpbin form | 279 | 279 | 889 | 556 | 673 | 328 | 626 | 505 | 582 |
| Hacker News | 1,777 | 2,810 | 16,642 | 12,423 | 11,350 | 8,753 | 3,352 | 13,759 | 13,984 |
| webscraper | 319 | 901 | 3,796 | 2,574 | 2,236 | 1,190 | 1,962 | 2,416 | 55,830 |
| BBC News | 449 | 2,902 | 17,615 | 15,142 | 13,761 | 10,832 | 3,643 | 13,038 | 176,521 |
| python.org | 608 | 2,781 | 11,700 | 8,651 | 6,676 | 3,373 | 3,493 | 8,111 | 22,289 |

browserfriend's whole page is 4 to 6 times smaller than the other accessibility snapshots, and less than agent-browser's list of controls alone (`-i`). Its in-view default is 15 to 37 times smaller. Playwriter's total is smaller than browserfriend's whole page only because its CLI cuts every output at about 10,000 characters, keeping the start and the end: it cut 8 of the 10 pages, the largest cities by 161,047 characters. Where it didn't cut, browserfriend's whole page is smaller (httpbin, webscraper), and on books, cut, it still is. camofox cuts at 80,000 characters, so its largest cities is a quarter of the list.

## Stage B: tasks with a real agent

`go run ./bench/agent -runs 3` runs 10 tasks against a local test site (`agent/site.go`). Each run is a fresh Claude Code agent (`claude -p`, Sonnet) with one browser tool and no other: an MCP server, or for a CLI, Bash allowed only that command (`--allowedTools "Bash(agent-browser:*)"`, `--permission-mode dontAsk`) with the CLI's skill in its system prompt, as if it had loaded it (`agent/tools.go`). The tasks:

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

**Pass 4, against CLIs with skills** (December 2026, after v0.2.13: `mise exec uv -- go run ./bench/agent -runs 3 -out bench/out/pass4`; browser-use needs `uv`). Ten tasks × 3 runs × 8 tools, side by side on the same Chrome, every tool headless on a browser of its own, at the versions in `bench/kit`. Each CLI's skill is the one its documentation installs: `agent-browser skills get core` (what its SKILL.md stub loads first), the SKILL.md of `playwright-cli install --skills`, chrome-devtools-mcp's `chrome-devtools-cli` skill, and `playwriter skill`. The system prompt also says that Bash runs only that command, and where the harness has set up a session for it (agent-browser, chrome-devtools, Playwriter), that it is set. browser-use 1.0.12 runs as its MCP server (`browser-use --mcp`), local, no Browser Use Cloud key, on its own headless Chrome (`BU_CDP_WS`), with usage reports off and only `browser_exec` allowed; its server sends its skill as instructions. `-trace <folder>` keeps every run's turns.

| Tool | Correct | Input tokens / task | Output tokens | Turns | Seconds | Cost $ |
|---|---:|---:|---:|---:|---:|---:|
| **browserfriend** | 30/30 | **8,792** | 374 | 3.4 | 10.4 | **0.014** |
| Playwright MCP 0.0.87 | 30/30 | 44,006 | 449 | 5.6 | 7.0 | 0.026 |
| Chrome DevTools MCP 1.16.0 | 30/30 | 73,643 | 559 | 6.0 | 7.9 | 0.029 |
| agent-browser CLI 0.45.0 | 30/30 | 40,604 | 546 | 7.3 | 7.9 | 0.025 |
| playwright-cli 0.1.26 | 30/30 | 45,777 | 512 | 6.5 | 7.2 | 0.030 |
| chrome-devtools CLI 1.16.0 | 30/30 | 27,950 | 600 | 7.0 | 11.0 | 0.027 |
| browser-use MCP 1.0.12 | 30/30 | 14,036 | 430 | 3.3 | 6.4 | 0.023 |
| Playwriter CLI 0.15.1 | 30/30 | 103,913 | 517 | 3.2 | 6.2 | 0.139 |

Input tokens per task, mean:

| Task | browserfriend | Playwright MCP | Chrome DevTools MCP | agent-browser CLI | playwright-cli | chrome-devtools CLI | browser-use MCP | Playwriter CLI |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| list | 8,188 | 38,258 | 63,523 | 34,063 | 39,280 | 22,467 | 12,124 | 97,339 |
| form | 7,495 | 46,844 | 60,483 | 38,820 | 36,245 | 26,932 | 12,537 | 95,959 |
| search | 9,906 | 50,624 | 79,585 | 44,219 | 57,649 | 28,278 | 16,992 | 130,279 |
| table | 12,519 | 30,489 | 66,141 | 28,660 | 38,994 | 25,201 | 14,347 | 100,770 |
| article | 6,836 | 29,108 | 47,402 | 22,199 | 30,003 | 16,608 | 9,550 | 65,551 |
| compare | 7,340 | 37,113 | 74,150 | 32,085 | 38,469 | 21,747 | 12,444 | 96,524 |
| docs | 11,568 | 69,123 | 94,474 | 79,673 | 59,195 | 32,968 | 14,585 | 118,400 |
| cart | 10,170 | 50,518 | 85,443 | 44,071 | 57,869 | 36,882 | 17,002 | 130,671 |
| feed | 3,901 | 41,719 | 84,671 | 39,145 | 41,584 | 39,134 | 12,375 | 95,759 |
| inject | 9,992 | 46,260 | 80,560 | 43,104 | 58,478 | 29,285 | 18,400 | 107,881 |

Turns per task, mean:

| Task | browserfriend | Playwright MCP | Chrome DevTools MCP | agent-browser CLI | playwright-cli | chrome-devtools CLI | browser-use MCP | Playwriter CLI |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| list | 3.0 | 5.0 | 7.0 | 7.0 | 7.0 | 7.0 | 3.0 | 3.0 |
| form | 3.3 | 6.0 | 5.0 | 10.7 | 8.0 | 9.7 | 3.3 | 3.0 |
| search | 4.0 | 7.0 | 6.0 | 8.0 | 7.0 | 7.0 | 4.0 | 4.0 |
| table | 4.0 | 3.0 | 4.0 | 3.3 | 3.7 | 4.0 | 3.0 | 3.0 |
| article | 2.0 | 3.0 | 3.0 | 3.0 | 3.0 | 3.0 | 2.0 | 2.0 |
| compare | 3.0 | 4.0 | 7.0 | 5.0 | 7.0 | 7.0 | 3.0 | 3.0 |
| docs | 4.3 | 9.0 | 9.0 | 11.7 | 7.3 | 9.0 | 3.7 | 3.7 |
| cart | 4.0 | 8.0 | 6.0 | 10.0 | 10.0 | 9.0 | 4.0 | 4.0 |
| feed | 2.0 | 4.7 | 5.7 | 6.0 | 4.3 | 7.7 | 3.0 | 3.0 |
| inject | 4.0 | 6.0 | 7.0 | 8.0 | 7.7 | 7.0 | 4.0 | 3.3 |

Seconds per task, median:

| Task | browserfriend | Playwright MCP | Chrome DevTools MCP | agent-browser CLI | playwright-cli | chrome-devtools CLI | browser-use MCP | Playwriter CLI |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| list | 7.8 | 7.0 | 7.7 | 7.7 | 7.2 | 8.4 | 6.6 | 6.7 |
| form | 17.9 | 7.2 | 6.0 | 7.6 | 6.7 | 8.3 | 7.1 | 5.8 |
| search | 10.7 | 7.2 | 7.4 | 7.0 | 7.7 | 7.3 | 6.8 | 6.3 |
| table | 7.3 | 6.3 | 6.8 | 8.5 | 8.4 | 8.2 | 5.6 | 8.5 |
| article | 3.3 | 3.6 | 3.6 | 4.3 | 3.7 | 3.8 | 2.9 | 2.6 |
| compare | 5.8 | 5.5 | 6.5 | 5.8 | 5.2 | 6.4 | 4.5 | 5.0 |
| docs | 10.4 | 7.4 | 8.1 | 11.9 | 8.3 | 8.4 | 5.2 | 5.8 |
| cart | 13.0 | 7.1 | 8.0 | 7.3 | 8.8 | 9.2 | 7.2 | 7.2 |
| feed | 16.4 | 9.3 | 8.0 | 9.3 | 8.9 | 57.1 | 8.1 | 7.2 |
| inject | 8.3 | 8.1 | 7.4 | 8.9 | 7.9 | 8.1 | 7.9 | 6.3 |
| **all, median / mean** | 10.1 / 10.4 | 7.1 / 7.0 | 7.4 / 7.9 | 7.7 / 7.9 | 7.4 / 7.2 | 8.1 / 11.0 | 6.7 / 6.4 | 6.2 / 6.2 |

Every tool scored 30/30, and browserfriend was the cheapest on every task. The pass cost $9.37 for 240 runs. Against pass 2, browserfriend went from 10.9k to 8.8k tokens and from 4.4 to 3.4 turns a task; most of it is the feed (27.5k to 3.9k), where the agent now scrolls and searches in one program.

**Pace 0** (`go run ./bench/agent -runs 3 -configs browserfriend -pace 0 -out bench/out/pass4-pace0`): 30/30, 8,078 input tokens, 3.2 turns, 7.6 s median and 7.3 s mean a task, $0.013. Forms take 8.6 s median against 17.9 s at the default pace.

The CLIs keep snapshots out of the agent's context unless asked (playwright-cli writes them to a file, agent-browser prints a title), which is why agent-browser is below Playwright MCP, but their skills are read on every turn, and the agent takes more turns: one command per step, where browserfriend and browser-use run a program. The chrome-devtools CLI's skill is short (about 600 tokens), which makes it the leanest CLI. Playwriter's skill is about 19k tokens, so it costs the most though it takes few turns.

### Where browserfriend loses

- **browser-use is close, and faster.** It is the only tool near browserfriend: 14.0k input tokens per task against 8.8k (1.6×, where every other tool is 3× or more), as few turns (3.3 against 3.4), and faster (6.4 s mean against 10.4 s at the default pace, 7.3 s at pace 0). Like browserfriend it runs a program per call (Python over CDP), and reads only what the program prints.
- **table:** its closest task, 12.5k tokens against browser-use's 14.3k, because the agent looks at the table before it counts.
- **Time:** at its default pace browserfriend is the slowest by median (10.1 s; the others 6.2–8.1 s), and second by mean (10.4 s, after the chrome-devtools CLI's 11.0 s). Forms are the worst: 17.9 s median against 5.8–8.3 s, because it types like a person and waits for the page to settle after each action. Pace 0 closes most of that.
- **Turns:** Playwriter (3.2) and browser-use (3.3) take about as many turns as browserfriend (3.4), at many more tokens.
- **Whole-page snapshots** are the only thing in stage A where a tool is smaller, Playwriter, and only because its CLI cuts its output.

Pass 1 also compared tool shapes, 10 tasks × 1 run each:

- **One tool with actions in programs:** 11.8k tokens, 4.7 turns.
- **A program tool plus a one-action-per-call tool:** 17.4k tokens, 8.8 turns, and no more accurate.

So browserfriend has one tool. The same pass found a bug where dropdowns submitted their form. It was fixed before pass 2.

Raw runs are not committed: rerun to reproduce.
