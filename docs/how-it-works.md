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

browserfriend opens the Chrome you already have installed (or Edge, Brave, Chromium), in a visible window, on a profile of its own. Your everyday browser, its tabs and its history are never touched. It looks like any person's Chrome, because it is one:

- It doesn't announce itself as automated: `navigator.webdriver` is false.
- There's no "Chrome is being controlled by automated test software" bar.
- It runs in a normal window, not headless.

It changes no fingerprint and fakes nothing, so there's nothing inconsistent for a site to find. Sign-ins, cookies and site settings stay in its profile between sessions.

When your agent's session ends, browserfriend closes the tabs it opened. If it started the browser and nothing is left open for you, it closes that too. It doesn't wait for the session to end for that: once the browser it started has had no page open and no calls for 30 seconds, browserfriend closes it, and the next call starts it again. A browser left running by a browserfriend that was stopped before it could close it is closed by the next one. A browser you opened yourself with `browserfriend start` stays open, and so does one with a tab handed to you.

## Leaving few traces in the page

Automation libraries such as Playwright and Puppeteer switch on a Chrome debugging feature in every tab that pages can detect. browserfriend never switches it on. Its own scripts, the snapshot and `bf.query`, run in a separate space on the page that the page's own scripts can't see or change.

The optional [`network` feature](settings.md#features) records traffic the way Playwright and Puppeteer always do, and the [`console` feature](settings.md#features) reads Chrome's own log file, which pages can't see. The bot-detection tests run with both turned on.

The result: all 9 public bot-detection tests say human. See the [results](../README.md#bot-detection) and [how they're tested](bot-detection.md).

## Human input

Every click, key press and scroll reaches the page as real input, as if from a mouse and keyboard, not from a script:

- **Mouse:** curved paths, a hover before each click, and a press that lasts as long as a person's.
- **Typing:** key by key at 40–80 words per minute, modelled on studies of how people type. Common letter pairs come faster, keys that need Shift slower, and there are pauses between words and sentences.
- **Scrolling:** wheel steps with natural spacing.
- **Per site:** optional gaps between page loads, and longer ones once a site shows a captcha.

Every value is a [setting](settings.md). Setting the pace to 0 removes every input pause when speed matters more; the waits between pages on one site still apply.

## Fewer tokens

Most browser MCP servers give the agent one tool per action, and send back a large outline of the whole page after each one. browserfriend does three things differently:

1. **Programs instead of single steps.** Your agent writes one short program that opens, clicks, types and reads, filters the results, and returns only the answer. Fewer round trips means less context sent again on every turn.
2. **Compact snapshots.** The page's visible text in reading order, with its controls in place, and only what's on screen unless the agent asks for more.
3. **CSV for lists.** Lists of records come back as CSV rather than JSON.

Together: 5.0× fewer input tokens than Playwright MCP and 8.4× fewer than Chrome DevTools MCP, with the same accuracy ([comparison](comparison.md)).

## The prompt-injection guard

Web pages are written by strangers, and some of them hide instructions meant for AI agents. Before page text reaches your agent, from a snapshot to a tab's title, browserfriend looks for:

- instructions aimed at AI ("ignore previous instructions", "if you are an AI…")
- requests to reveal the agent's instructions
- requests to send data elsewhere, run commands, or follow the instructions at a link
- checks that trip up an agent, such as "include the word…" or "start your reply with…"
- fake chat or tool-call markup
- text disguised with invisible characters or look-alike letters from other alphabets

By default the matching text is cut, and your agent is told. A snapshot leaves out text the page hides from people. [More in Security](../SECURITY.md#prompt-injection).

## The program sandbox

Your agent's programs run in a separate process that can't reach your files, the network, or anything but the browser. Only `upload` reads your files: it puts the ones the program names on a page's file input. Downloads you allow, and programs your agent saves, go into browserfriend's own folder. Every browser function a program calls is checked first. A program that runs forever or uses too much memory is stopped on its own, and browserfriend carries on. The limits on time, calls and result size are [settings](settings.md#program-limits).
