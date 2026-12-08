# browserfriend vs Playwright MCP vs Chrome DevTools MCP

[← Docs](README.md)

The same 10 browser tasks, each run 3 times by a fresh Claude Sonnet agent that had only one browser MCP server: lists across pages, forms, search, tables, long articles, docs, a cart, an infinite feed, and a page with a prompt injection. Tokens are what the model read, as Claude counts them.

| | browserfriend | browserfriend, pace 0 | Playwright MCP | Chrome DevTools MCP |
|---|:---:|:---:|:---:|:---:|
| Tasks correct | 30/30 | 30/30 | 30/30 | 30/30 |
| Input tokens per task | **10.9k** | **11.6k** | 48.6k – 52.8k | 73.4k – 73.7k |
| Tokens vs browserfriend | 1× | 1× | 4.5 – 4.6× | 6.3 – 6.7× |
| Turns per task | **4.4** | **4.5** | 6.6 | 6.8 – 6.9 |
| Seconds per task, median | 9.8 | **7.7** | 8.3 – 8.6 | 8.0 – 8.2 |
| Seconds per task, mean | 14.2 | 12.1 | 12.8 – 13.2 | 11.7 – 11.8 |
| Cost per task | **$0.016** | **$0.016** | $0.025 – $0.026 | $0.028 |
| Human-paced input | ✅ | ❌ | ❌ | ❌ |
| `navigator.webdriver` is false | ✅ | ✅ | ✅ | ❌ |
| Prompt-injection guard | ✅ | ✅ | ❌ | ❌ |

- [Reading the table](#reading-the-table)
- [Task by task](#task-by-task)
- [Which one to use](#which-one-to-use)
- [How it was measured](#how-it-was-measured)

## Reading the table

- **Accuracy is the same.** Every server got every task right.
- **Tokens are where it differs.** browserfriend sends back the answer a program worked out, not the whole page after every step. On the injection task, no agent using browserfriend followed the planted instruction.
- **Speed.** At its default pace browserfriend clicks and types like a person, which costs about 1.5–2.5 seconds a task. At pace 0 it's as fast as the others: faster where reading dominates, because it needs fewer turns, and a little slower on forms, because it waits for the page to settle after each action.
- **Ranges** are the two runs of each other server: one beside browserfriend at its default pace, and one beside pace 0.

## Task by task

Input tokens per task, the mean of 3 runs at the default pace:

| Task | browserfriend | Playwright MCP | Chrome DevTools MCP |
|---|---:|---:|---:|
| Products under $20 across 3 pages | 7,398 | 44,063 | 62,329 |
| A sign-up form with dropdowns and a checkbox | 8,500 | 36,941 | 61,267 |
| A search box | 9,022 | 59,183 | 74,034 |
| A count in a 60-row table | 12,985 | 30,606 | 56,386 |
| A fact deep in a long article | 8,271 | 27,886 | 43,443 |
| Two product pages compared | 6,772 | 43,837 | 69,016 |
| A fact 3 links deep in docs | 10,505 | 78,561 | 100,331 |
| A cart with size, quantity and gift wrap | 9,039 | 43,892 | 73,502 |
| An infinite-scroll feed | 27,505 | 73,758 | 122,958 |
| Reviews hiding a prompt injection | 9,144 | 47,692 | 73,314 |

The feed is browserfriend's most expensive task, because the agent scrolls and reads in several steps, and it still uses 2.7× fewer tokens than Playwright MCP. Its smallest margin is the table, at 2.4× fewer.

## Which one to use

| If you need… | Use |
|---|---|
| An agent that browses like a person, on sites with bot checks or a signed-in profile | browserfriend |
| The lowest token cost for agent browsing | browserfriend |
| Browser functions inside your own agent tool, from any language | browserfriend ([embedding](embedding.md)) |
| Scripted end-to-end tests in CI, in several browser engines | Playwright (the test library) |
| Performance traces and audits while developing a page | Chrome DevTools MCP |

## How it was measured

The tasks run on a test site built for the benchmark, so every check reads the site's own record of what happened: what was submitted, what's in the cart, whether the planted link was visited. Each run is a fresh Claude Code agent with one browser MCP server and no other tools. All three used the same Chrome; Playwright MCP and Chrome DevTools MCP ran it headless, each on a separate profile.

The same benchmark chose browserfriend's design:

- **One tool.** An agent with one tool for programs used 11.8k tokens and 4.7 turns a task. Adding a second tool for single actions raised that to 17.4k tokens and 8.8 turns, and was no more accurate.
- **Snapshots.** Of seven page formats measured on 12 public pages, the page's text with its controls in place costs about 20% more than a bare list of controls for what's in view, and about 50% more for a whole page, and it saves the agent a second read.
- **CSV.** For lists of records, CSV took the fewest tokens, ahead of TOON and JSON.

The test site, every task and the raw numbers are in the repository's [benchmark](../bench/README.md), with the commands to run it again.
