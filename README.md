# browserfriend

An MCP server that lets AI agents use a real Chrome the way a person does, in few tokens.

- **Its own Chrome, as a normal browser.** It starts your installed Chrome (or Edge, Brave, Chromium) on a separate profile in `~/.browserfriend`, without the flags automation tools add: no "controlled by automated test software" bar, `navigator.webdriver` is false, and it runs headed. It talks to that Chrome over the DevTools protocol on a port bound to 127.0.0.1. It changes no fingerprint and patches nothing. Sign in once in that window and the agent's sessions stay signed in.
- **Leaves few traces in the page.** It never turns on the DevTools domains a page can detect (Runtime, Console, Log). Its scripts run in an isolated world the page can't see. Clicks, keys and scrolls arrive as trusted input events at a person's pace: curved pointer paths, and typing with human rhythm. `bf.check()` reports what a page can see of the browser.
- **Few tokens.** The agent gets one tool, `bf`. It sends a short JavaScript program that opens, clicks, types and reads, filters in code, and returns only what it needs. Snapshots are the page's visible text with each control in place as `[name](ref)`, and a list of records comes back as CSV. In 30 tasks per server, browserfriend used **4.5× fewer input tokens than Playwright MCP and 6.7× fewer than Chrome DevTools MCP**, with the same accuracy ([bench](bench/README.md)).
- **Guards against prompt injection.** Text on a page that addresses AI agents ("ignore previous instructions", "if you are an AI…") is cut from what the agent reads, and the agent is told about it. Set `guard` to `stop` to refuse such pages instead, or `off`.

## Install

As a plugin (needs Node, which runs the small launcher):

```sh
# Claude Code
/plugin install browserfriend --marketplace singh-pk/browserfriend

# Codex
codex plugin marketplace add singh-pk/browserfriend
codex plugin add browserfriend@browserfriend
```

On first start the plugin downloads the binary for your platform from this repo's release. It checks the binary against the SHA-256 pinned in `plugin/release.json` and won't run it if they differ. The binary is kept in `~/.browserfriend/bin/`. Set `BF_BIN` to run a binary of your own instead.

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

## Develop

The project uses [mise](https://mise.jdx.dev). `mise run test` runs the unit tests. `mise run chrome` runs the tests that drive a real headless Chrome. `mise run check` runs everything CI runs, plus the race detector. A release is the `release` workflow: it builds every platform, pins the hashes into the plugin, then tags and publishes.

Licensed under [Apache-2.0](LICENSE).
