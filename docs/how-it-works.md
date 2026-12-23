# How it works

[← Docs](README.md)

What happens between your agent's request and its answer, and why browserfriend looks human, uses few tokens and stays safe.

- [One request, step by step](#one-request-step-by-step)
- [Its own, normal Chrome](#its-own-normal-chrome)
- [Leaving few traces in the page](#leaving-few-traces-in-the-page)
- [Human input](#human-input)
- [Fewer tokens](#fewer-tokens)
- [The prompt-injection guard](#the-prompt-injection-guard)
- [The program sandbox](#the-program-sandbox)

## One request, step by step

```mermaid
flowchart LR
    A[AI agent] -- "one bf program" --> S[browserfriend]
    S -- "runs it in" --> W[sandboxed worker]
    W -- "bf.* calls" --> S
    S -- "DevTools protocol, 127.0.0.1" --> C[its own Chrome]
    S -- "only what the program returns,<br>screened by the guard" --> A
```

1. **Your agent writes a program.** Instead of one call per click, it sends one short JavaScript program to the `bf` tool.
2. **The program runs in a sandbox.** A separate worker process runs it, with no way to reach your files or the network.
3. **Each `bf.*` call goes to the browser.** browserfriend checks the call, then drives its own Chrome over the DevTools protocol, on your computer only.
4. **Only the answer comes back.** The program returns what it needs, the guard screens it for hidden instructions, and that's all your agent reads.

## Its own, normal Chrome

browserfriend opens the Chrome you already have, or Edge, Brave or Chromium, in a visible window with a profile of its own. Your everyday browser, its tabs and its history are never touched.

It looks like any person's Chrome, because it is one.

- It doesn't announce itself as automated, and `navigator.webdriver` is false.
- There's no "Chrome is being controlled by automated test software" bar.
- It runs in a normal window, not headless.

It changes no fingerprint and fakes nothing, so there's nothing inconsistent for a site to find. Sign-ins, cookies and site settings stay in its profile between sessions.

**When it closes.** When your agent's session ends, browserfriend closes the tabs it opened, and the browser too if it started it and nothing is left open for you. It also closes a browser it started once that browser has had no page open and no calls for 30 seconds, and the next call starts it again.

A browser you opened with `browserfriend start` stays open, and so does one with a tab handed to you. A browser left behind by a browserfriend that stopped too early is closed by the next one.

## Leaving few traces in the page

Automation libraries such as Playwright and Puppeteer switch on a Chrome debugging feature in every tab, and pages can detect it. browserfriend never switches it on. Its own scripts, the snapshot and `bf.query`, run in a separate space on the page that the page's own scripts can't see or change.

The [`network`, `console` and `capture` features](settings.md#features) stay out of sight too. `network` records traffic the way Playwright and Puppeteer always do, and `console` reads Chrome's own log file, which pages can't see. The bot-detection tests run with both turned on. `capture` copies what Chrome has already drawn, so a page gets no event from a screenshot or a recording.

All 9 public bot-detection tests say human. See the [results and how they're tested](bot-detection.md#public-test-sites).

## Human input

Every click, key press and scroll reaches the page as real input from a mouse and keyboard, not from a script.

| Input | How it's human |
|---|---|
| Mouse | Curved paths, a hover before each click, and a press that lasts as long as a person's |
| Typing | Key by key at 40 to 80 words per minute, modelled on studies of how people type. Common letter pairs come faster, keys that need Shift slower, with pauses between words and sentences. |
| Scrolling | Wheel steps with natural spacing |
| Per site | Optional waits between page loads, and longer ones once a site shows a captcha |

Every value is a [setting](settings.md). When speed matters more, set the [pace](settings.md#pace) to 0 to remove every input pause. The waits between pages on one site still apply.

## Fewer tokens

Most browser MCP servers give the agent one tool per action, and send back a large outline of the whole page after each one. browserfriend does three things differently.

1. **Programs instead of single steps.** Your agent writes one short program that opens, clicks, types and reads, filters the results, and returns only the answer. Fewer round trips means less context sent again on every turn.
2. **Compact snapshots.** A snapshot is the page's visible text in reading order, with its controls in place, and only what's on screen unless the agent asks for more.
3. **CSV for lists.** Lists of records come back as CSV rather than JSON.

Together, that's 5.0× fewer input tokens than Playwright MCP and 8.4× fewer than Chrome DevTools MCP, with the same accuracy. The [comparison](comparison.md) has the numbers.

## The prompt-injection guard

Web pages are written by strangers, and some hide instructions meant for AI agents. Before any page text reaches your agent, from a snapshot to a tab's title, browserfriend looks for these.

- Instructions aimed at AI, such as "ignore previous instructions" or "if you are an AI"
- Requests to reveal the agent's instructions
- Requests to send data elsewhere, run commands, or follow the instructions at a link
- Checks that trip up an agent, such as "include the word" or "start your reply with"
- Fake chat or tool-call markup
- Text disguised with invisible characters or look-alike letters from other alphabets

By default the matching text is cut, and your agent is told. A snapshot also leaves out text the page hides from people. [Security](../SECURITY.md#prompt-injection) has more, and the [`guard` setting](settings.md#prompt-injection-guard) changes what happens.

## The program sandbox

Your agent's programs run in a separate process that can reach only the browser.

| A program can | A program can't |
|---|---|
| Call browserfriend's functions, each checked first | Read or write your files, except as below |
| Put files you allow on a page's file input with `upload` | Reach the network on its own |
| Save programs and allowed downloads in browserfriend's own folder | Run forever or use too much memory, because it's stopped and browserfriend carries on |

The limits on time, calls and result size are [settings](settings.md#program-limits).
