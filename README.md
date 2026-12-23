<div align="center">

<img src="plugin/assets/icon.png" width="96" height="96" alt="browserfriend logo">

# browserfriend

**A browser MCP server that lets AI agents use a real Chrome like a person: at a human pace, hard to tell from a person, with 5.0× fewer tokens than Playwright MCP and 8.4× fewer than Chrome DevTools MCP.**

Works with Claude Code, Codex, Cursor, VS Code, Claude Desktop, Windsurf, Gemini CLI, Cline and any other MCP client.

[![test](https://github.com/singh-pk/browserfriend/actions/workflows/test.yml/badge.svg)](https://github.com/singh-pk/browserfriend/actions/workflows/test.yml)
[![release](https://badgen.net/github/release/singh-pk/browserfriend)](https://github.com/singh-pk/browserfriend/releases/latest)
[![npm](https://badgen.net/npm/v/browserfriend)](https://www.npmjs.com/package/browserfriend)
[![License](https://badgen.net/badge/license/Apache-2.0/blue)](LICENSE)
[![Glama score](https://glama.ai/mcp/servers/singh-pk/browserfriend/badges/score.svg)](https://glama.ai/mcp/servers/singh-pk/browserfriend)

[Website](https://browserfriend.pages.dev) · [Install](#install) · [Bot detection](#bot-detection) · [Use cases](#use-cases) · [Docs](docs/README.md) · [Benchmark](docs/comparison.md) · [FAQ](docs/faq.md)

</div>

## Why browserfriend

- 🧑 **Acts like a person.** Real clicks, typing and scrolling at a human pace, with curved mouse paths and a natural typing rhythm ([how](docs/how-it-works.md#human-input)).
- 🕵️ **Hard to tell from a person.** A normal, visible Chrome with no automation flags or detectable DevTools features. All 9 bot-detection tests say human ([results](#bot-detection), [why](docs/how-it-works.md#leaving-few-traces-in-the-page)).
- 🪙 **Fewer tokens.** Short programs in, only the answer out: **8.4× fewer tokens than Chrome DevTools MCP** ([benchmark](docs/comparison.md)).
- 🔒 **Its own browser.** A separate Chrome profile, apart from your everyday one. Sign in once and the agent stays signed in. On macOS, a pop-up that jumps to the front hands your screen straight back ([signing in](docs/usage.md#signing-in)).
- 🛡️ **Blocks prompt injection.** Page text aimed at AI agents, like "ignore previous instructions…", is cut before your agent reads it, even when disguised with invisible characters or look-alike letters ([how](docs/how-it-works.md#the-prompt-injection-guard)).
- 🙋 **You stay in charge.** Your agent signs in with passwords from your keychain and never sees them. Keep it to the sites you name, have payments and forms wait for your yes, and pick which files it can upload or download ([settings](docs/settings.md#sites)).
- 📦 **Sandboxed programs.** The agent's code runs in a separate process with no file or network access, and limits on time, calls and memory ([sandbox](docs/how-it-works.md#the-program-sandbox)).
- 🧰 **Extras when you need them.** Screenshots, GIF recordings, network requests and console errors, and handing a tab to you to sign in. Turn each on or off ([features](docs/settings.md#features)).
- 🧩 **Build on it.** Put the browser functions in your own project's tool, next to your own, from any language ([embedding](docs/embedding.md)).

## Bot detection

Every public bot-detection test we run says human. Each site is opened by an agent, in a visible Chrome at the default pace ([how it's tested and why it passes](docs/bot-detection.md)):

<!-- detect:start -->
| Site | Result | Details | Last run |
|---|---|---|---|
| [browserscan](https://www.browserscan.net/bot-detection) | 🟢 human | all 17 checks pass | [2026-12-24](detect/results/browserscan.json), Chrome 159 |
| [creepjs](https://abrahamjuliot.github.io/creepjs/) | 🟢 human | headless 0%, stealth 0% (like headless 25%, normal for desktop Chrome) | [2026-12-24](detect/results/creepjs.json), Chrome 159 |
| [deviceandbrowserinfo-behaviour](https://deviceandbrowserinfo.com/are_you_a_bot_interactions) | 🟢 human | all 26 checks pass | [2026-12-24](detect/results/deviceandbrowserinfo-behaviour.json), Chrome 159 |
| [deviceandbrowserinfo](https://deviceandbrowserinfo.com/are_you_a_bot) | 🟢 human | all 22 checks pass | [2026-12-24](detect/results/deviceandbrowserinfo.json), Chrome 159 |
| [fingerprint-botd](https://fingerprintjs.github.io/BotD/main/) | 🟢 human | all 18 checks pass | [2026-12-24](detect/results/fingerprint-botd.json), Chrome 159 |
| [incolumitas](https://bot.incolumitas.com/) | 🟢 human | 35 of 36 checks pass. Known false alarm on every Chrome: fpscanner.WEBDRIVER | [2026-12-24](detect/results/incolumitas.json), Chrome 159 |
| [pixelscan](https://pixelscan.net/bot-check) | 🟢 human | "You're Definitely a Human", all 97 checks pass | [2026-12-24](detect/results/pixelscan.json), Chrome 159 |
| [rebrowser](https://bot-detector.rebrowser.net/) | 🟢 human | all 20 checks pass | [2026-12-24](detect/results/rebrowser.json), Chrome 159 |
| [sannysoft](https://bot.sannysoft.com/) | 🟢 human | all 24 checks pass | [2026-12-24](detect/results/sannysoft.json), Chrome 159 |
<!-- detect:end -->

On real sites behind bot protection, [Stealth Bench V2](https://github.com/browser-use/browser-infra-stealth-bench)'s 100 hard sites, run from a home network: only looking at each page, browserfriend got through on 82% of attempts, where a plain Chrome on the same network got through on 26%. Clicking a captcha's checkbox when one shows, as your agent does by default, it got through on 88.5% ([real-site results](docs/bot-detection.md#real-sites)).

## Use cases

| Use case | What browserfriend does |
|---|---|
| 🔎 **Research and data extraction** | Read search results, docs, tables, articles and endless feeds, and get lists back as CSV ([examples](docs/programs.md#recipes)). |
| 🔐 **Signed-in work** | Sites you've signed in to once, like email, CRMs and your internal tools, with saved passwords your agent never sees ([signing in](docs/usage.md#signing-in)). |
| ⚙️ **Workflow automation** | Repetitive web work done for you: forms, dashboards, admin panels, uploads. Save a program that works and run it again, from your agent or your terminal ([saved programs](docs/programs.md#saved-programs)). |
| 🧪 **Testing web apps** | Click through your app as a user would, fill in forms, and report what breaks, with the console errors and failed requests behind it, and a screenshot or recording to show you ([more](docs/faq.md#can-i-use-it-to-test-my-web-app)). |
| 🤖 **Sites that turn away bots** | Human-paced input in a normal Chrome gets through where automation is blocked ([real sites](docs/bot-detection.md#real-sites)). |
| 🧭 **Safer agent browsing** | A separate profile, the injection guard, and pacing that backs off after a captcha ([security](SECURITY.md)). |

## Install

Needs Chrome, Edge, Brave or Chromium, and Node 18 or later. Runs on macOS, Linux and Windows.

**All your apps**

```sh
npx browserfriend setup
```

It adds itself to each of Claude Code, Codex, Cursor, VS Code, Claude Desktop, Windsurf and Gemini CLI that it finds.

**Claude Code**

```sh
/plugin install browserfriend --marketplace singh-pk/browserfriend
```

**Codex**

```sh
codex plugin marketplace add singh-pk/browserfriend
codex plugin add browserfriend@browserfriend
```

**Cursor**

```json
{ "mcpServers": { "browserfriend": { "command": "npx", "args": ["-y", "browserfriend@latest"] } } }
```

Add it to `~/.cursor/mcp.json`.

**VS Code**

```json
{ "servers": { "browserfriend": { "command": "npx", "args": ["-y", "browserfriend@latest"] } } }
```

Add it to your user `mcp.json` (run **MCP: Open User Configuration**).

**Claude Desktop, Windsurf, Cline, Zed, or any MCP client**

```json
{ "mcpServers": { "browserfriend": { "command": "npx", "args": ["-y", "browserfriend@latest"] } } }
```

Add it to the client's MCP settings; some name the key differently. For an agent with only a shell, `npx browserfriend skill install` adds a skill that teaches it `browserfriend run`.

Then ask your agent: *"Open news.ycombinator.com and list the top 5 stories."*

Updates, installing with Go, how the download is verified, and `npx browserfriend doctor` when something doesn't work: [docs/install.md](docs/install.md).

## How it compares

The same 10 browser tasks, 3 runs each, by a Claude Sonnet agent ([full results](docs/comparison.md)):

| | browserfriend | Playwright MCP | Chrome DevTools MCP |
|---|:---:|:---:|:---:|
| Tasks correct | 30/30 | 30/30 | 30/30 |
| Input tokens per task | **8.8k** | 44.0k | 73.6k |
| Cost per task | **$0.014** | $0.026 | $0.029 |
| Human-paced input | ✅ | ❌ | ❌ |
| `navigator.webdriver` is false | ✅ | ✅ | ❌ |
| Prompt-injection guard | ✅ | ❌ | ❌ |

Beside five more tools, browser-use MCP and four browser CLIs, browserfriend used the fewest tokens and cost the least too: browser-use came closest, at 1.6× its tokens ([all eight](docs/comparison.md#against-browser-clis-and-browser-use)).

## Documentation

| Guide | What's in it |
|---|---|
| [Quickstart](docs/quickstart.md) | Install, check it works, and have your agent read its first page |
| [Install](docs/install.md) | Plugins, npm, Go, updates, your own binary |
| [Working with your agent](docs/usage.md) | How to ask, sign-ins, captchas, speed |
| [Writing programs](docs/programs.md) | Reading and acting on pages, recipes, saved programs |
| [Running from a shell](docs/shell.md) | Programs from a terminal or a script, and the skill for shell-only agents |
| [Functions](docs/functions.md) | Every function a program calls, with arguments, results and examples |
| [Settings](docs/settings.md) | Every setting, its default, and whether your agent can change it |
| [Commands and files](docs/commands.md) | Every command and flag, the home folder, a project's config file |
| [How it works](docs/how-it-works.md) | Why it looks human, and why it needs few tokens |
| [Bot detection](docs/bot-detection.md) | How the test sites and real sites are tested, why it passes, how to rerun it |
| [Embedding](docs/embedding.md) | browserfriend as a feature of your own project, in any language, in your own tool |
| [Comparison](docs/comparison.md) | The benchmark against Playwright MCP, Chrome DevTools MCP, browser-use and four browser CLIs |
| [FAQ](docs/faq.md) | Common questions |
| [Security](SECURITY.md) | Prompt injection, what isn't hidden, reporting a vulnerability |

## Contributing

Issues and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md). If browserfriend is useful to you, a ⭐ helps others find it.

Licensed under [Apache-2.0](LICENSE).
