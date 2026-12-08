# How it works

[← Docs](README.md)

```mermaid
flowchart LR
    A[AI agent] -- "one bf program" --> S[browserfriend]
    S -- "runs it in" --> W[sandboxed worker]
    W -- "bf.* calls" --> S
    S -- "DevTools protocol, 127.0.0.1" --> C[its own Chrome]
    S -- "only what the program returns,<br>screened by the guard" --> A
```

- [Its own, normal Chrome](#its-own-normal-chrome)
- [Leaving few traces in the page](#leaving-few-traces-in-the-page)
- [Human input](#human-input)
- [Fewer tokens](#fewer-tokens)
- [The prompt-injection guard](#the-prompt-injection-guard)
- [The program sandbox](#the-program-sandbox)

## Its own, normal Chrome

browserfriend starts your installed Chrome (or Edge, Brave, Chromium), visible and on a profile of its own in `~/.browserfriend`, apart from your everyday browser. It uses none of the flags automation tools add:

- `navigator.webdriver` is false.
- There's no "Chrome is being controlled by automated test software" bar.
- It runs headed, not headless.

It changes no fingerprint and patches nothing, so there's no inconsistency for a site to find. Sign-ins, cookies and site settings stay in the profile between sessions. When a session ends, it closes the tabs it opened. A browser that you opened (`browserfriend start`) keeps running, and so does one with a page left open for you. A browser the session started with nothing left in it closes.

## Leaving few traces in the page

Playwright, Puppeteer and chromedp turn on the DevTools protocol's `Runtime` domain in every tab, and pages can detect that. browserfriend never turns on `Runtime`, `Console` or `Log`. With `features.network` on it turns on `Network`, as Playwright and Puppeteer always do; the detection tests below run with it on. With `features.console` on, it reads the console from Chrome's own log file, which pages can't see, rather than through `Runtime`. Its own scripts, the snapshot and `bf.query`, run in an *isolated world*: a separate JavaScript context on the same page, which the page's scripts can't see or tamper with.

The result: all 9 public bot-detection tests we run say human. See the [results](../README.md#bot-detection) and [how they're tested](bot-detection.md).

## Human input

Every click, key and scroll is a trusted input event, as if it came from a real mouse and keyboard, not a script calling `element.click()`:

- **Mouse:** curved paths, a hover before the click, and a press of human length.
- **Typing:** key by key at 40–80 words per minute, using a model from keystroke studies. Common letter pairs come faster, shifted keys slower, and there are pauses at word and sentence breaks.
- **Scrolling:** wheel steps with natural spacing.
- **Per site:** optional gaps between page loads, and a longer backoff once a site shows a captcha.

Every value is a [setting](settings.md). `timing.pace: 0` removes all pauses when speed matters more.

## Fewer tokens

Most browser MCP servers expose a tool per action, and return a large accessibility tree after each one. browserfriend does three things differently:

1. **One tool, programs instead of calls.** The agent writes a short program that opens, clicks, types and reads in one go, filters in code, and returns only the answer. Fewer turns means less context resent each turn.
2. **Compact snapshots.** The page's visible text in reading order, with controls inline as `[role: name](ref)`, by default only what is in view.
3. **CSV for lists.** Lists of records come back as CSV instead of JSON.

Together: 4.5× fewer input tokens than Playwright MCP, 6.7× fewer than Chrome DevTools MCP ([comparison](comparison.md)).

## The prompt-injection guard

Text on web pages is written by strangers, and some of it targets AI agents. Before page text reaches the agent, browserfriend scans it for:

- instructions aimed at AI ("ignore previous instructions", "if you are an AI…")
- requests to reveal the system prompt
- text hidden with invisible characters or look-alike letters from other scripts

By default the matching text is cut and the agent is told. Hidden page text never reaches the agent at all. [More](../SECURITY.md#prompt-injection).

## The program sandbox

Agent programs run in a separate worker process with a JavaScript engine that has no file system, network, timers or modules. Everything a program does goes through `bf` calls, which the server checks. A program that loops forever, recurses too deeply or fills memory ends its own worker, never the server. Limits on time, calls and result size are [settings](settings.md#program-limits).
