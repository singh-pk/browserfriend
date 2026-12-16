<div align="center">

<img src="plugin/assets/icon.png" width="96" height="96" alt="browserfriend logo">

# browserfriend

**A browser MCP server that lets AI agents use a real Chrome like a person: at a human pace, hard to tell from a person, with 4.5× fewer tokens than Playwright MCP and 6.7× fewer than Chrome DevTools MCP.**

Works with Claude Code, Codex, Cursor, VS Code, Claude Desktop, Windsurf, Cline and any other MCP client.

[![test](https://github.com/singh-pk/browserfriend/actions/workflows/test.yml/badge.svg)](https://github.com/singh-pk/browserfriend/actions/workflows/test.yml)
[![release](https://badgen.net/github/release/singh-pk/browserfriend)](https://github.com/singh-pk/browserfriend/releases/latest)
[![npm](https://badgen.net/npm/v/browserfriend)](https://www.npmjs.com/package/browserfriend)
[![License](https://badgen.net/badge/license/Apache-2.0/blue)](LICENSE)

[Website](https://browserfriend.pages.dev) · [Install](#install) · [Bot detection](#bot-detection) · [Use cases](#use-cases) · [Docs](docs/README.md) · [Benchmark](docs/comparison.md) · [FAQ](docs/faq.md)

</div>

## Why browserfriend

- 🧑 **Acts like a person.** Real clicks, typing and scrolling at a human pace, with curved mouse paths and a natural typing rhythm.
- 🕵️ **Hard to tell from a person.** A normal, visible Chrome with no automation flags or detectable DevTools features. All 9 bot-detection tests say human ([results](#bot-detection)).
- 🪙 **Fewer tokens.** Short programs in, only the answer out: **6.7× fewer tokens than Chrome DevTools MCP** ([benchmark](docs/comparison.md)).
- 🔒 **Its own browser.** A separate Chrome profile, apart from your everyday browser. Sign in once and the agent stays signed in.
- 🛡️ **Blocks prompt injection.** Page text aimed at AI agents, like "ignore previous instructions…", is cut before your agent ever reads it.
- 📦 **Sandboxed programs.** The agent's code runs in a separate process with no file or network access, and limits on time, calls and memory.
- 🧰 **Extras when you need them.** Network requests, console errors, and handing a tab to you to sign in. Each is off until you turn it on ([features](docs/settings.md#features)).
- 🧩 **Build on it.** Put the browser functions in your own project's tool, next to your own, from any language ([embedding](docs/embedding.md)).

## Bot detection

Every public bot-detection test we run says human. Each site is opened by an agent, in a visible Chrome at the default pace ([how it's tested and why it passes](docs/bot-detection.md)):

<!-- detect:start -->
| Site | Result | Details | Last run |
|---|---|---|---|
| [browserscan](https://www.browserscan.net/bot-detection) | 🟢 human | all 17 checks pass | [2026-12-08](detect/results/browserscan.json), Chrome 158 |
| [creepjs](https://abrahamjuliot.github.io/creepjs/) | 🟢 human | headless 0%, stealth 0% (like headless 25%, normal for desktop Chrome) | [2026-12-08](detect/results/creepjs.json), Chrome 158 |
| [deviceandbrowserinfo-behaviour](https://deviceandbrowserinfo.com/are_you_a_bot_interactions) | 🟢 human | all 26 checks pass | [2026-12-08](detect/results/deviceandbrowserinfo-behaviour.json), Chrome 158 |
| [deviceandbrowserinfo](https://deviceandbrowserinfo.com/are_you_a_bot) | 🟢 human | all 22 checks pass | [2026-12-08](detect/results/deviceandbrowserinfo.json), Chrome 158 |
| [fingerprint-botd](https://fingerprintjs.github.io/BotD/main/) | 🟢 human | all 18 checks pass | [2026-12-08](detect/results/fingerprint-botd.json), Chrome 158 |
| [incolumitas](https://bot.incolumitas.com/) | 🟢 human | 35 of 36 checks pass. Known false alarm on every Chrome: fpscanner.WEBDRIVER | [2026-12-08](detect/results/incolumitas.json), Chrome 158 |
| [pixelscan](https://pixelscan.net/bot-check) | 🟢 human | "You're Definitely a Human", all 97 checks pass | [2026-12-08](detect/results/pixelscan.json), Chrome 158 |
| [rebrowser](https://bot-detector.rebrowser.net/) | 🟢 human | all 20 checks pass | [2026-12-08](detect/results/rebrowser.json), Chrome 158 |
| [sannysoft](https://bot.sannysoft.com/) | 🟢 human | all 24 checks pass | [2026-12-08](detect/results/sannysoft.json), Chrome 158 |
<!-- detect:end -->

On real sites behind bot protection, [Stealth Bench V2](https://github.com/browser-use/browser-infra-stealth-bench)'s 100 hard sites, run from a home network: only looking at each page, browserfriend got through on 78% of attempts, where a plain Chrome on the same network got through on 25.5%. Clicking a captcha's checkbox when one shows, as your agent does by default, it got through on 87% ([real-site results](docs/bot-detection.md#real-sites)).

## Use cases

| Use case | What browserfriend does |
|---|---|
| 🔎 **Research and data extraction** | Read search results, docs, tables and articles, and get lists back as CSV. |
| 🧪 **Testing web apps** | Click through your app as a user would, fill in forms, and report what breaks, with the console errors and failed requests behind it. |
| ⚙️ **Workflow automation** | Repetitive web work done for you: forms, dashboards, admin panels, uploads. |
| 🔐 **Signed-in work** | Sites you've signed in to once, like email, CRMs and your internal tools. |
| 🤖 **Sites that turn away bots** | Human-paced input in a normal Chrome gets through where automation is blocked. |
| 🧭 **Safer agent browsing** | A separate profile, the injection guard, and pacing that backs off after a captcha. |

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

**Cursor, VS Code, Claude Desktop, Windsurf, Cline, Zed, or any MCP client**

```json
{ "mcpServers": { "browserfriend": { "command": "npx", "args": ["-y", "browserfriend@latest"] } } }
```

Some clients name the key differently, such as `servers` in VS Code. Or let it add itself to every client it finds: `npx browserfriend setup`. For an agent with only a shell, `npx browserfriend skill install` adds a skill that teaches it `browserfriend run`.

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
| [Bot detection](docs/bot-detection.md) | How the sites are tested, why it passes, how to rerun it |
| [Embedding](docs/embedding.md) | browserfriend as a feature of your own project, in any language, in your own tool |
| [Comparison](docs/comparison.md) | The benchmark against Playwright MCP and Chrome DevTools MCP |
| [FAQ](docs/faq.md) | Common questions |
| [Security](SECURITY.md) | Prompt injection, what isn't hidden, reporting a vulnerability |

## Contributing

Issues and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md). If browserfriend is useful to you, a ⭐ helps others find it.

Licensed under [Apache-2.0](LICENSE).
