# browserfriend vs Playwright MCP vs Chrome DevTools MCP

[← Docs](README.md)

The same 10 browser tasks: lists across pages, forms, search, tables, long articles, docs, a cart, an infinite feed, and a prompt injection. Each was run 3 times by a fresh Claude Sonnet agent that had only one browser MCP server. Tokens are what the model read, as Claude counts them.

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

## Reading the table

- **Ranges** are the two runs of each competitor: one beside browserfriend at its default pace, and one beside pace 0.
- **Accuracy is the same.** Every server got every task right.
- **Tokens are where it differs.** browserfriend returns the answer a program computed, not the whole page after every step. In the injection task, no agent using browserfriend followed the planted instruction.
- **Speed.** At its default pace browserfriend clicks and types like a person, which costs about 1.5–2.5 seconds a task. At pace 0 it is as fast as the others. It's a little slower on forms, because it waits for the page to settle after each action, and faster where reading dominates.

## Which one to use

| If you need… | Use |
|---|---|
| An agent that browses like a person, on sites with bot checks or a signed-in profile | browserfriend |
| The lowest token cost for agent browsing | browserfriend |
| Browser functions inside your own agent tool, from any language | browserfriend ([embedding](embedding.md)) |
| Scripted end-to-end tests in CI, in several browser engines | Playwright (the test library) |
| Performance traces, network and console inspection while developing a page | Chrome DevTools MCP |

## Method

The test site, the task list, the per-task numbers, and the format study behind snapshots and CSV are in [bench/README.md](../bench/README.md). Rerun it with `go run ./bench/agent -runs 3`.
