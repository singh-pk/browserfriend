# FAQ

[← Docs](README.md)

Short answers to what people ask most, each with a link to the full story.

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

**Using it**
- [Something doesn't work. Where do I start?](#something-doesnt-work-where-do-i-start)
- [How do I update it?](#how-do-i-update-it)
- [Can several agents use it at once?](#can-several-agents-use-it-at-once)
- [Where are my sign-ins and settings kept?](#where-are-my-sign-ins-and-settings-kept)

**Detection and speed**
- [Will websites detect it as a bot?](#will-websites-detect-it-as-a-bot)
- [A site blocks me. Can it use a VPN or proxy?](#a-site-blocks-me-can-it-use-a-vpn-or-proxy)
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

Both give the agent one tool per action, and send back an outline of the whole page after each one. They drive the browser the way test automation does. browserfriend differs in three ways.

- **Fewer tokens.** The agent sends one short program per step and gets back only the answer. That's 5.0× fewer tokens than Playwright MCP and 8.4× fewer than Chrome DevTools MCP on the same tasks, with the same accuracy ([comparison](comparison.md)).
- **Human input.** Clicks and typing come at a human pace with natural movement, not instantly.
- **Fewer traces.** It never switches on the Chrome debugging feature pages can detect, and it guards against prompt injection.

Playwright, the test library, remains the better tool for scripted end-to-end test suites across browser engines.

### Can I use it to test my web app?

Yes, for agent-driven testing. Ask the agent to go through a flow as a user would ("sign up, add two items to the cart, check out, and report anything that looks broken"), and it clicks, types and reads the result.

Because input arrives as real mouse and keyboard events, it exercises your app the way a person does. The agent also sees failed requests and uncaught errors, can read what your app's API returned, and can save [screenshots and recordings](functions.md#screenshot) of what it did. For repeatable assertions in CI, keep using a test framework like Playwright.

### Can I build it into my own project?

Yes, from any language. Your agent then gets one tool under your project's name, with the browser functions and yours side by side, so one program can use both. See [Embedding](embedding.md).

## Using it

### Something doesn't work. Where do I start?

Run `npx browserfriend doctor`. It checks the browser, your settings and your AI apps, and says what to fix. The quickstart's [table of common problems](quickstart.md#if-something-doesnt-work) covers the rest.

### How do I update it?

If your app starts it with `npx -y browserfriend@latest`, it picks up each new release when your app starts it. The Claude Code and Codex plugins and a Go install each take one or two commands, listed in [Install](install.md#updating). Restart your app afterwards.

### Can several agents use it at once?

Yes. Agents that share a home folder share one Chrome and its sign-ins, and each keeps to its own tabs. They also share the [waits between page loads](settings.md#per-site-pacing) on each site, so two agents on one site load its pages no faster than one would.

### Where are my sign-ins and settings kept?

In `~/.browserfriend`, with your sign-ins in its browser profile and your settings in `settings.json`. Saved passwords are in your computer's keychain instead. [Commands and files](commands.md#the-home-folder) lists every file.

## Detection and speed

### Will websites detect it as a bot?

It's built not to look like one. It runs a normal, visible Chrome without automation flags, never switches on the debugging feature pages can detect, and sends real, human-paced input. All 9 public bot-detection sites it's tested on, from rebrowser, CreepJS, BrowserScan, pixelscan and others, say human. See the [results](bot-detection.md#public-test-sites) and [real sites](bot-detection.md#real-sites).

Detection is an arms race, so no tool can promise never to be flagged. Your IP address and network are not hidden, as [the next question](#a-site-blocks-me-can-it-use-a-vpn-or-proxy) explains.

### A site blocks me. Can it use a VPN or proxy?

Yes, through your computer's own settings. Some sites block by network address rather than by browser, such as addresses from cloud servers, some VPNs and busy office networks. To check, open the site in your everyday Chrome on the same network. If that's blocked too, the address is the reason, and no browser setting changes it.

browserfriend's Chrome follows your computer's proxy settings, and a VPN that routes all your traffic covers it as well. So connect a VPN, or set a proxy in your system's network settings, and it goes through that. If the proxy asks for a password, sign in once in browserfriend's window. Set your computer's time zone and language to match the VPN's country, because a browser in one country on an address in another is itself a sign of a bot.

### Can it solve captchas?

It clicks a captcha's checkbox the way you would, but it doesn't solve puzzles. When a captcha shows one, your agent is told, and it can ask you to solve it in the browser window.

The checkboxes it clicks are Cloudflare Turnstile, reCAPTCHA's "I'm not a robot" and hCaptcha's. If you'd rather solve every captcha yourself, set [`captchas`](settings.md#captchas) to `person`. With the optional [session feature](settings.md#features) on, your agent can bring that tab to the front for you. browserfriend also waits longer between pages on that site for the next hour, in every agent that uses it.

### How do I make it faster?

Ask your agent to set the pace to 0 for the session, or change the [pace setting](settings.md#pace) for good. Anything between 0 and 1 is faster than the default. At pace 0 it's about as fast as Playwright MCP and Chrome DevTools MCP ([comparison](comparison.md)). The waits between pages on one site still apply.

### Can it run headless, on a server or in CI?

browserfriend runs a visible Chrome on purpose, because headless Chrome is easy for sites to detect. So it needs a desktop session. It's made for agents working alongside a person, not for unattended CI pipelines.

## Privacy and safety

### Does it use my everyday Chrome profile?

No. It uses a separate profile in `~/.browserfriend`, so your own browser, tabs and history aren't touched. Sign in to a site once in the browserfriend window, and the agent stays signed in there.

### Does it send my data anywhere?

No. browserfriend has no telemetry. It runs on your computer and talks only to its own Chrome, through a port only your own computer can reach.

Installing and updating it are the only other times it goes online. npm installs the program from the npm registry, and the plugins download it once from GitHub. Each is checked against a hash before it runs ([install](install.md#how-the-download-is-checked)). Started as `npx -y browserfriend@latest`, npx asks the npm registry for a newer version each time your app starts it.

### Is it safe to let an AI agent browse the web?

browserfriend reduces the main risks.

- **Prompt injection.** Page text aimed at AI agents is cut before the agent reads it.
- **Isolation.** The browser profile is separate from yours, and the agent's programs run in a sandbox with no file or network access.
- **Limits.** Each program has limits on time, calls and result size.
- **Your accounts.** You can keep the agent to the sites you name, and have changes on a site, such as a payment, wait for your yes ([settings](settings.md#sites)). A [saved sign-in](usage.md#signing-in) lets it sign in without ever seeing your password.
- **Your files.** You can keep uploads to folders you name, and downloads are refused unless you allow them ([settings](settings.md#uploads-and-downloads)).

The injection guard is a filter, not a guarantee. Treat what an agent read on the web the way you would treat anything a stranger wrote. [Security](../SECURITY.md) has the full picture.
