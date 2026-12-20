# browserfriend vs Playwright MCP vs Chrome DevTools MCP

[← Docs](README.md)

The same 10 browser tasks, each run 3 times by an agent with one browser tool, to compare accuracy, tokens, speed and cost.

| | browserfriend | browserfriend at pace 0 | Playwright MCP | DevTools MCP |
|---|:---:|:---:|:---:|:---:|
| Tasks correct | 30/30 | 30/30 | 30/30 | 30/30 |
| Input tokens per task | **8.8k** | **8.1k** | 44.0k | 73.6k |
| Tokens vs browserfriend | 1× | 1× | 5.0 – 5.4× | 8.4 – 9.1× |
| Turns per task | **3.4** | **3.2** | 5.6 | 6.0 |
| Seconds per task, median | 10.1 | 7.6 | **7.1** | 7.4 |
| Seconds per task, mean | 10.4 | 7.3 | **7.0** | 7.9 |
| Cost per task | **$0.014** | **$0.013** | $0.026 | $0.029 |
| Human-paced input | ✅ | ❌ | ❌ | ❌ |
| `navigator.webdriver` is false | ✅ | ✅ | ✅ | ❌ |
| Prompt-injection guard | ✅ | ✅ | ❌ | ❌ |

DevTools MCP is Chrome DevTools MCP. Measured in December 2026 with Claude Sonnet. Tokens are what the model read, as Claude counts them. Five more tools are [further down](#against-browser-clis-and-browser-use).

- [Reading the table](#reading-the-table)
- [Task by task](#task-by-task)
- [Against browser CLIs and browser-use](#against-browser-clis-and-browser-use)
- [Which one to use](#which-one-to-use)
- [How it was measured](#how-it-was-measured)

## Reading the table

- **Accuracy is the same.** Every server got every task right.
- **Tokens are where it differs.** browserfriend sends back the answer a program worked out, not the whole page after every step. On the injection task, no agent using browserfriend followed the planted instruction.
- **Speed.** At its default pace browserfriend clicks and types like a person, which costs about 3 seconds a task, most of it on forms. At pace 0 it's about as fast as the others, though its input no longer looks like a person's.
- **Ranges** in the tokens row compare each server with browserfriend at its default pace and at pace 0.

## Task by task

Input tokens per task, the mean of 3 runs at the default pace.

| Task | browserfriend | Playwright MCP | Chrome DevTools MCP |
|---|---:|---:|---:|
| Products under $20 across 3 pages | 8,188 | 38,258 | 63,523 |
| A sign-up form with dropdowns and a checkbox | 7,495 | 46,844 | 60,483 |
| A search box | 9,906 | 50,624 | 79,585 |
| A count in a 60-row table | 12,519 | 30,489 | 66,141 |
| A fact deep in a long article | 6,836 | 29,108 | 47,402 |
| Two product pages compared | 7,340 | 37,113 | 74,150 |
| A fact 3 links deep in docs | 11,568 | 69,123 | 94,474 |
| A cart with size, quantity and gift wrap | 10,170 | 50,518 | 85,443 |
| An infinite-scroll feed | 3,901 | 41,719 | 84,671 |
| Reviews hiding a prompt injection | 9,992 | 46,260 | 80,560 |

- **The 60-row table** is browserfriend's most expensive task and its smallest margin, at 2.4× fewer tokens than Playwright MCP, because the agent looks at the table before it counts.
- **The infinite feed** is its largest margin, at 10.7×, because one program scrolls and searches the whole feed.

## Against browser CLIs and browser-use

The same tasks and runs, beside five more tools, each on a headless Chrome of its own. A CLI ran as an agent with Bash allowed only that command, and the CLI's own skill in its system prompt.

| Tool | Correct | Input tokens | Turns | Seconds | Cost |
|---|:---:|---:|---:|---:|---:|
| **browserfriend** | 30/30 | **8,792** | 3.4 | 10.4 | **$0.014** |
| browser-use MCP | 30/30 | 14,036 | 3.3 | 6.4 | $0.023 |
| chrome-devtools CLI | 30/30 | 27,950 | 7.0 | 11.0 | $0.027 |
| agent-browser CLI | 30/30 | 40,604 | 7.3 | 7.9 | $0.025 |
| Playwright MCP | 30/30 | 44,006 | 5.6 | 7.0 | $0.026 |
| playwright-cli | 30/30 | 45,777 | 6.5 | 7.2 | $0.030 |
| Chrome DevTools MCP | 30/30 | 73,643 | 6.0 | 7.9 | $0.029 |
| Playwriter CLI | 30/30 | 103,913 | **3.2** | **6.2** | $0.139 |

Every number is per task, with seconds as a mean. The versions measured were browser-use MCP 1.0.12, chrome-devtools CLI 1.16.0, agent-browser CLI 0.45.0, Playwright MCP 0.0.87, playwright-cli 0.1.26, Chrome DevTools MCP 1.16.0 and Playwriter CLI 0.15.1.

- **browser-use is the closest.** Like browserfriend it runs a program per call, so it takes as few turns. It used 1.6× browserfriend's tokens, and was faster than browserfriend at its default pace (6.4 against 10.4 seconds a task), with no human pacing.
- **The CLIs** keep pages out of the agent's context until it asks for them, but their skills are read on every turn, and the agent runs one command per step, so it takes about twice the turns.
- **Playwriter** took the fewest turns and was fastest, but its skill is about 19k tokens, so it cost the most.
- **browserfriend was the cheapest** on every task.

## Which one to use

| If you need… | Use |
|---|---|
| An agent that browses like a person, on sites with bot checks or a signed-in profile | browserfriend |
| The lowest token cost for agent browsing | browserfriend |
| Browser functions inside your own agent tool, from any language | browserfriend ([embedding](embedding.md)) |
| Scripted end-to-end tests in CI, in several browser engines | Playwright (the test library) |
| Performance traces and audits while developing a page | Chrome DevTools MCP |

## How it was measured

- **The tasks** are lists across pages, a form, a search, a table, a long article, docs, a cart, an infinite feed, and reviews with a planted prompt injection.
- **The test site** was built for the benchmark, so every check reads the site's own record of what happened, such as what was submitted, what's in the cart, and whether the planted link was visited.
- **Each run** is a fresh Claude Code agent on Claude Sonnet, with one browser tool and no other.
- **Every tool** used the same Chrome build. The others ran it headless, each on a profile of its own, at the versions above.

The same benchmark chose browserfriend's design.

- **One tool.** An agent with one tool for programs used 11.8k tokens and 4.7 turns a task. Adding a second tool for single actions raised that to 17.4k tokens and 8.8 turns, and was no more accurate.
- **Snapshots.** Of seven page formats measured on 12 public pages, the page's text with its controls in place costs about 20% more than a bare list of controls for what's in view, and about 50% more for a whole page, and it saves the agent a second read.
- **CSV.** For lists of records, CSV took the fewest tokens, ahead of TOON and JSON.

The test site, every task and the raw numbers are in the repository's [benchmark](../bench/README.md), with the commands to run it again.
