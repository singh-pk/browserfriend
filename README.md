# browserfriend

[![test](https://github.com/singh-pk/browserfriend/actions/workflows/test.yml/badge.svg)](https://github.com/singh-pk/browserfriend/actions/workflows/test.yml)
[![release](https://img.shields.io/github/v/release/singh-pk/browserfriend)](https://github.com/singh-pk/browserfriend/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/singh-pk/browserfriend.svg)](https://pkg.go.dev/github.com/singh-pk/browserfriend)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

An MCP server that lets AI agents use a real Chrome the way a person does, in few tokens.

- **Its own Chrome, as a normal browser.** It starts your installed Chrome (or Edge, Brave, Chromium) on a separate profile in `~/.browserfriend`, without the flags automation tools add: no "controlled by automated test software" bar, `navigator.webdriver` is false, and it runs headed. It talks to that Chrome over the DevTools protocol on a port bound to 127.0.0.1. It changes no fingerprint and patches nothing. Sign in once in that window and the agent's sessions stay signed in.
- **Leaves few traces in the page.** It never turns on the DevTools domains a page can detect (Runtime, Console, Log). Its scripts run in an isolated world the page can't see. Clicks, keys and scrolls arrive as trusted input events at a person's pace: curved pointer paths, and typing with human rhythm. `bf.check()` reports what a page can see of the browser. All 9 bot-detection tests on 8 public sites say human: rebrowser, sannysoft, CreepJS, BrowserScan, deviceandbrowserinfo (including its typed-and-clicked behaviour test), BotD, incolumitas and pixelscan. See [SECURITY.md](SECURITY.md) for the results, and `mise run detect` to rerun them.
- **Few tokens.** The agent gets one tool, `bf`. It sends a short JavaScript program that opens, clicks, types and reads, filters in code, and returns only what it needs. Snapshots are the page's visible text with each control in place as `[name](ref)`, and a list of records comes back as CSV. In 30 tasks per server, browserfriend used **4.5× fewer input tokens than Playwright MCP and 6.7× fewer than Chrome DevTools MCP**, with the same accuracy ([bench](bench/README.md)).
- **Guards against prompt injection.** Text on a page that addresses AI agents ("ignore previous instructions", "if you are an AI…") is cut from what the agent reads, and the agent is told about it. Set `guard` to `stop` to refuse such pages instead, or `off`.

## How it compares

The same 10 browser tasks (lists across pages, forms, search, tables, long articles, docs, a cart, an infinite feed, a prompt injection), each run 3 times by a fresh Claude Sonnet agent with only that server. Tokens are what the model read. Method and per-task numbers are in [bench](bench/README.md).

| | browserfriend | browserfriend, pace 0 | Playwright MCP | Chrome DevTools MCP |
|---|---:|---:|---:|---:|
| Correct | 30/30 | 30/30 | 30/30 | 30/30 |
| Input tokens per task | **10.9k** | **11.6k** | 48.6k – 52.8k | 73.4k – 73.7k |
| Tokens vs browserfriend | 1× | 1× | 4.5 – 4.6× | 6.3 – 6.7× |
| Turns per task | **4.4** | **4.5** | 6.6 | 6.8 – 6.9 |
| Seconds per task, median | 9.8 | **7.7** | 8.3 – 8.6 | 8.0 – 8.2 |
| Seconds per task, mean | 14.2 | 12.1 | 12.8 – 13.2 | 11.7 – 11.8 |
| Cost per task | **$0.016** | **$0.016** | $0.025 – $0.026 | $0.028 |
| Human-paced input | yes | no | no | no |
| `navigator.webdriver` | false | false | false | true |
| Prompt-injection guard | yes | yes | no | no |

Ranges are the two runs of each competitor: once beside browserfriend at its default pace, once beside pace 0. At the default pace browserfriend clicks and types like a person, which costs 1–2 seconds a task. At pace 0 it is as fast as the others, slower on forms (it waits for the page to settle after each action) and faster where reading dominates.

## Install

As a plugin, or from npm in any other client (both need Node, which runs the small launcher):

```sh
# Claude Code
/plugin install browserfriend --marketplace singh-pk/browserfriend

# Codex
codex plugin marketplace add singh-pk/browserfriend
codex plugin add browserfriend@browserfriend
```

In any other MCP client (Cursor, VS Code, Claude Desktop, Windsurf, Cline...), add it as a server that runs with `npx`:

```json
{ "mcpServers": { "browserfriend": { "command": "npx", "args": ["-y", "browserfriend@latest"] } } }
```

On first start the plugin (or the npm package) downloads the binary for your platform from this repo's release. It checks the binary against the SHA-256 pinned in `plugin/release.json` and won't run it if they differ. The binary is kept in `~/.browserfriend/bin/`. Set `BF_BIN` to run a binary of your own instead.

To update, refresh the marketplace and update the plugin, then restart the client:

```sh
claude plugin marketplace update browserfriend && claude plugin update browserfriend@browserfriend
codex plugin marketplace upgrade && codex plugin add browserfriend@browserfriend
```

With npx, `browserfriend@latest` picks up a new release whenever the client starts it. To stay on one release, name it instead, as in `browserfriend@0.1.0`.

Claude Code can also do this by itself: turn on auto-update for the browserfriend marketplace under `/plugin` → Marketplaces. Each release pins its own binary, so the next start downloads the new one, checks it, and removes the old one. Your profile and settings in `~/.browserfriend` stay as they are.

Without the plugin, with Go:

```sh
go install github.com/singh-pk/browserfriend/cmd/browserfriend@latest
claude mcp add browserfriend -- browserfriend   # or: codex mcp add browserfriend -- browserfriend
```

Any MCP client can run `browserfriend` over stdio. `--home DIR` puts the profile and settings somewhere other than `~/.browserfriend`.

## Functions

| | |
|---|---|
| `open({url, tab?})` | load a URL, in a new tab unless `tab` is given |
| `snapshot({tab?, full?, links?})` | what is in view (`full`: the whole page), with refs for the controls |
| `query({tab?, js})` | run JavaScript on the page's DOM, in the isolated world |
| `click({ref})`, `type({ref, text, clear?, submit?})`, `select({ref, option})`, `press({key})`, `scroll({dy?})`, `upload({ref, files})` | act like a person |
| `back()`, `wait({text?, ms?})`, `tabs()`, `close({tab})` | navigate |
| `settings({...})`, `check()` | change the settings for the session; see what pages see |

`bf.help(name)` gives a function's arguments. `bf.batch([[name, args], ...])` runs several reads at once.

## Settings

Everything below is optional. Put any part of it in `~/.browserfriend/settings.json`, or have the agent call `bf.settings({...})` to change it for the session. Durations are in milliseconds. A `[low, high]` range is drawn at random each time, mostly inside the range.

```jsonc
{
  "browser": {"port": 9230, "kind": "chrome", "executable": ""},
  "timing": {
    "pace": 1,                          // scales every pause and the typing; 0 means no pauses
    "move_step_ms": [6, 16], "move_bend": 0.6,
    "hover_ms": [60, 180], "click_hold_ms": [40, 110],
    "wheel_step_ms": [30, 90], "wheel_spread": 0.15,
    "key_pause_ms": [90, 350], "key_hold_ms": [60, 120],
    "input_ack_ms": 8000,
    "typing": {"wpm": [40, 80], "think_ms": 650, "hold_ms": 85, "interval_ms": [25, 4000], "...": "see humanize.Style"}
  },
  "site_gap_ms": [0, 0],                // wait between page loads on one site
  "captcha_gap_ms": [30000, 90000],     // the wait once a site has shown a captcha
  "guard": "cut",                       // cut, stop or off
  "program": {"time_ms": 120000, "calls": 100, "result": 100000, "parallel": 4}
}
```

## Contributing

Issues and pull requests are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) covers the setup, the project layout, how tests are organized, and how a release is made. Report security problems privately, as [SECURITY.md](SECURITY.md) describes.

Licensed under [Apache-2.0](LICENSE).
