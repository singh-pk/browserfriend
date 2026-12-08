# FAQ

[← Docs](README.md)

**Getting started**
- [What is browserfriend?](#what-is-browserfriend)
- [What is an MCP server?](#what-is-an-mcp-server)
- [Which AI apps does it work with?](#which-ai-apps-does-it-work-with)
- [Which operating systems and browsers does it support?](#which-operating-systems-and-browsers-does-it-support)
- [Is it free?](#is-it-free)

**Compared with other tools**
- [How is it different from Playwright MCP and Chrome DevTools MCP?](#how-is-it-different-from-playwright-mcp-and-chrome-devtools-mcp)
- [Can I use it to test my web app?](#can-i-use-it-to-test-my-web-app)
- [Can I build it into my own project?](#can-i-build-it-into-my-own-project)

**Detection and speed**
- [Will websites detect it as a bot?](#will-websites-detect-it-as-a-bot)
- [Can it solve captchas?](#can-it-solve-captchas)
- [How do I make it faster?](#how-do-i-make-it-faster)
- [Can it run headless, on a server or in CI?](#can-it-run-headless-on-a-server-or-in-ci)

**Privacy and safety**
- [Does it use my everyday Chrome profile?](#does-it-use-my-everyday-chrome-profile)
- [Does it send my data anywhere?](#does-it-send-my-data-anywhere)
- [Is it safe to let an AI agent browse the web?](#is-it-safe-to-let-an-ai-agent-browse-the-web)

---

## Getting started

### What is browserfriend?

browserfriend is an open-source MCP server that gives AI agents a real Chrome browser to use. The agent can open pages, read them, click, type, fill in forms and upload files. It acts at a human pace in a normal, visible browser, and uses far fewer tokens than other browser MCP servers.

### What is an MCP server?

The [Model Context Protocol](https://modelcontextprotocol.io) (MCP) is a standard way to give AI apps new tools. An MCP server provides the tools, and an AI app such as Claude Code, Codex or Cursor connects to it. browserfriend provides one tool, `bf`, which controls a browser.

### Which AI apps does it work with?

Any app that supports MCP servers. There are plugins for Claude Code and Codex. Cursor, VS Code, Claude Desktop, Windsurf, Cline, Zed and others run it with `npx` ([install](install.md)).

### Which operating systems and browsers does it support?

macOS, Linux and Windows, on x64 and arm64. It works with Chrome, Edge, Brave and Chromium.

### Is it free?

Yes. browserfriend is open source under the Apache-2.0 license.

## Compared with other tools

### How is it different from Playwright MCP and Chrome DevTools MCP?

Both give the agent one tool per action, and the agent reads the page as a whole accessibility-tree snapshot. They drive the browser the way test automation does. browserfriend differs in three ways:

- **Fewer tokens.** The agent sends one short program per step and gets back only the answer: 4.5× fewer tokens than Playwright MCP and 6.7× fewer than Chrome DevTools MCP on the same tasks, with the same accuracy ([comparison](comparison.md)).
- **Human input.** Clicks and typing come at a human pace with natural movement, not instantly.
- **Fewer traces.** It doesn't turn on the DevTools features pages can detect, and it guards against prompt injection.

Playwright, the test library, remains the better tool for scripted end-to-end test suites across browser engines.

### Can I use it to test my web app?

Yes, for agent-driven testing. Ask the agent to go through a flow as a user would ("sign up, add two items to the cart, check out, and report anything that looks broken"), and it clicks, types and reads the result.

Because input arrives as real mouse and keyboard events, it exercises your app the way a person does. Turn on the `network` and `console` [features](settings.md#features), and the agent also sees failed requests and uncaught errors, and can read what your app's API returned. For repeatable assertions in CI, keep using a test framework like Playwright.

### Can I build it into my own project?

Yes, from any language. Write your project's functions as tools of an ordinary MCP server, and run browserfriend with `--config`. The agent then gets one tool under your project's name, holding the browser functions and yours together, so one program can call both. Go projects can also embed it in their own process. You can also drive the browser from your own code, through any MCP client. See [Embedding](embedding.md).

## Detection and speed

### Will websites detect it as a bot?

It's built not to look like one. It runs a normal, visible Chrome without automation flags, never turns on detectable DevTools features, and sends real, human-paced input. All 9 public bot-detection tests we run, from rebrowser, CreepJS, BrowserScan, pixelscan and others, say human. See the [results](../README.md#bot-detection) and [how they're tested](bot-detection.md).

Detection is an arms race, so no tool can promise never to be flagged. Your IP address and network are not hidden.

### Can it solve captchas?

No. When a page shows a captcha, the agent is told, and it can ask you to solve it in the browser window (with `features.session` on, it brings that tab to the front for you). browserfriend also slows down on that site afterwards (`captcha_gap_ms`).

### How do I make it faster?

Set `timing.pace` to `0`, or lower than `1`, in [settings](settings.md#pace), or ask the agent to do it for the session. At pace 0 it's as fast as Playwright MCP and Chrome DevTools MCP.

### Can it run headless, on a server or in CI?

browserfriend runs a visible Chrome on purpose, because headless Chrome is easy for sites to detect. So it needs a desktop session. It's made for agents working alongside a person, not for unattended CI pipelines.

## Privacy and safety

### Does it use my everyday Chrome profile?

No. It uses a separate profile in `~/.browserfriend`, so your own browser, tabs and history aren't touched. Sign in to a site once in the browserfriend window, and the agent stays signed in there.

### Does it send my data anywhere?

No. browserfriend has no telemetry. It runs on your computer and talks only to its own Chrome, over a port bound to 127.0.0.1. The plugin and npm package make one network request of their own: downloading the release binary from GitHub, checked against a pinned SHA-256 hash.

### Is it safe to let an AI agent browse the web?

browserfriend reduces the main risks:

- **Prompt injection:** page text aimed at AI agents is cut before the agent reads it.
- **Isolation:** the browser profile is separate from yours, and the agent's programs run in a sandbox with no file or network access.
- **Limits:** each program has limits on time, calls and result size.

The injection guard is a filter, not a guarantee. Treat what an agent read on the web the way you would treat anything a stranger wrote. See [SECURITY.md](../SECURITY.md).
