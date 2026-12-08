<div align="center">

<img src="plugin/assets/icon.png" width="96" height="96" alt="browserfriend logo">

# browserfriend

**A browser MCP server that lets AI agents use a real Chrome like a person: at a human pace, hard to tell from a person, with 4.5× fewer tokens than Playwright MCP.**

Works with Claude Code, Codex, Cursor, VS Code, Claude Desktop, Windsurf, Cline and any other MCP client.

[![test](https://github.com/singh-pk/browserfriend/actions/workflows/test.yml/badge.svg)](https://github.com/singh-pk/browserfriend/actions/workflows/test.yml)
[![release](https://img.shields.io/github/v/release/singh-pk/browserfriend?cacheSeconds=3600)](https://github.com/singh-pk/browserfriend/releases/latest)
[![npm](https://img.shields.io/npm/v/browserfriend?cacheSeconds=3600)](https://www.npmjs.com/package/browserfriend)
[![Go Reference](https://pkg.go.dev/badge/github.com/singh-pk/browserfriend.svg)](https://pkg.go.dev/github.com/singh-pk/browserfriend)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

[Install](#install) · [Use cases](#use-cases) · [Docs](docs/README.md) · [Benchmark](docs/comparison.md) · [FAQ](docs/faq.md)

</div>

## Why browserfriend

- 🧑 **Acts like a person.** Clicks, typing and scrolling are real input events at a human pace, with curved mouse paths and natural typing rhythm.
- 🕵️ **Hard to tell from a person.** A normal, visible Chrome with no automation flags, which never turns on the DevTools features pages can detect. All 9 public bot-detection tests say human ([results](SECURITY.md#bot-detection)).
- 🪙 **Few tokens.** One tool: the agent sends a short JavaScript program and gets back only what it asked for. **4.5× fewer tokens than Playwright MCP, 6.7× fewer than Chrome DevTools MCP** ([benchmark](docs/comparison.md)).
- 🔒 **Its own browser.** A separate Chrome profile, apart from your everyday browser. Sign in once and the agent stays signed in.
- 🛡️ **Guards against prompt injection.** Page text aimed at AI agents ("ignore previous instructions…") is cut before the agent reads it.
- 📦 **Sandboxed programs.** The agent's code runs in a separate, limited process with no file or network access, and with limits on time, calls and memory.

## Use cases

| Use case | What browserfriend does |
|---|---|
| 🔎 **Research and data extraction** | Read search results, docs, tables and long articles; get lists back as CSV. |
| 🧪 **Testing web apps** | Let an agent click through your app as a user would, fill in forms, and report what breaks. |
| ⚙️ **Workflow automation** | Repetitive web work: forms, dashboards, admin panels, uploads. |
| 🔐 **Signed-in work** | Sites you've signed in to once: email, CRMs, internal tools. |
| 🤖 **Sites that turn away bots** | Human-paced input in a normal Chrome gets through where automation tools are blocked. |
| 🧭 **Safer agent browsing** | A separate profile, the injection guard, and per-site pacing that backs off after a captcha. |

## Install

Needs Chrome (or Edge, Brave, Chromium) and Node. Runs on macOS, Linux and Windows.

**Claude Code**

```sh
/plugin install browserfriend --marketplace singh-pk/browserfriend
```

**Codex**

```sh
codex plugin marketplace add singh-pk/browserfriend
codex plugin add browserfriend@browserfriend
```

**Cursor, VS Code, Claude Desktop, Windsurf, Cline, or any MCP client**

```json
{ "mcpServers": { "browserfriend": { "command": "npx", "args": ["-y", "browserfriend@latest"] } } }
```

Then ask your agent: *"Open news.ycombinator.com and list the top 5 stories."*

Updates, installing with Go, and how the download is verified: [docs/install.md](docs/install.md).

## How it compares

The same 10 browser tasks, 3 runs each, by a Claude Sonnet agent ([full results](docs/comparison.md)):

| | browserfriend | Playwright MCP | Chrome DevTools MCP |
|---|:---:|:---:|:---:|
| Tasks correct | 30/30 | 30/30 | 30/30 |
| Input tokens per task | **10.9k** | 48.6k | 73.7k |
| Cost per task | **$0.016** | $0.025 | $0.028 |
| Human-paced input | ✅ | ❌ | ❌ |
| `navigator.webdriver` is false | ✅ | ✅ | ❌ |
| Prompt-injection guard | ✅ | ❌ | ❌ |

## Documentation

| Guide | What's in it |
|---|---|
| [Install](docs/install.md) | Plugins, npm, Go, updates, your own binary |
| [Usage](docs/usage.md) | The `bf` tool, its functions, example programs, what a snapshot looks like |
| [Settings](docs/settings.md) | Pace, timing, per-site gaps, the guard, program limits |
| [How it works](docs/how-it-works.md) | Why it looks human, and why it needs few tokens |
| [Comparison](docs/comparison.md) | The benchmark against Playwright MCP and Chrome DevTools MCP |
| [FAQ](docs/faq.md) | Common questions |
| [Security](SECURITY.md) | Bot-detection results, prompt injection, reporting a vulnerability |

## Contributing

Issues and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md). If browserfriend is useful to you, a ⭐ helps others find it.

Licensed under [Apache-2.0](LICENSE).
