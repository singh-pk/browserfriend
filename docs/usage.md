# Usage

[← Docs](README.md)

You don't use browserfriend directly. You ask your agent for something, and your agent uses the browser to do it. This page covers how to ask, how sign-ins and captchas work, and what your agent sees and sends, if you want to follow along.

- [Asking your agent](#asking-your-agent)
- [Signing in](#signing-in)
- [When it needs you](#when-it-needs-you)
- [Speed](#speed)
- [What your agent sees](#what-your-agent-sees)
- [Functions](#functions)
- [Example programs](#example-programs)

## Asking your agent

Ask for the result you want, in plain words. Your agent opens the pages, clicks, types and reads in browserfriend's window, and brings back only the answer.

- "Open news.ycombinator.com and list the top 5 stories with their links."
- "Find the cheapest flight from Lisbon to Berlin on 12 March on airline.example."
- "Sign up on app.example with my work email, then tell me what the welcome email asks me to do."

A few things help:

- **Say what you want back.** "List the name and price of each laptop under $1000" gets you just that, and costs fewer tokens than "look at the laptops".
- **Name the site** when you know it, rather than asking the agent to search.
- **Ask for a format** when you'll use the result elsewhere: a table, a list, or CSV.

## Signing in

browserfriend's browser has its own profile, apart from your everyday browser, and keeps its sign-ins between sessions. Sign in to a site once, and your agent stays signed in there.

To sign in before you ask for anything, open the browser yourself with the site's address:

```sh
npx browserfriend start https://site.example/login
```

Use `browserfriend start` instead if you installed with Go. Options such as `--home` can go before or after `start`. The window stays open after your agent's session ends. You can also just let your agent open the site, and sign in when it asks you to.

## When it needs you

browserfriend doesn't solve captchas. When a page shows one, your agent is told, and it can ask you to solve it in the browser window. browserfriend then waits longer between page loads on that site.

With the [`session` feature](settings.md#features) turned on, your agent can also bring a tab to the front for you, for a captcha, a sign-in or anything else it needs a person for. That tab stays open after the session ends, so you can finish in your own time.

When a page opens a dialog, browserfriend answers it so the page doesn't freeze, and tells your agent what it said. An alert is acknowledged. A confirmation, a prompt or a "leave site?" question is declined, so nothing is agreed to on your behalf.

## Speed

browserfriend clicks, scrolls and types at a person's pace, because that is what sites expect. When speed matters more, ask your agent to "set the pace to 0 for this session", or set it for good in [settings](settings.md#pace). At pace 0 it's as fast as other browser MCP servers, but sites that watch behaviour may notice.

## What your agent sees

browserfriend gives your agent one tool, `bf`. Rather than one call per click, your agent writes a short JavaScript program that calls `bf` functions, filters what it finds, and returns only what you asked for:

```js
bf.open({ url: "news.ycombinator.com" });
return bf.query({ js: `
  return [...document.querySelectorAll('.titleline > a')].slice(0, 5)
    .map(a => ({ title: a.innerText, url: a.href }))` });
```

Lists come back as CSV, the most compact form for a model to read:

```csv
title,url
Show HN: …,https://…
```

To read a page, your agent takes a snapshot: the visible text in reading order, with each control in place and a short reference to act on:

```text
t1 https://example.com/login "Sign in"
Sign in to Example
[textbox: Email = "ada@example.com"](e1)
[textbox: Password](e2)
[checkbox: Remember me (checked)](e3)
[button: Sign in](e4) [Forgot password?](e5)
```

Then it acts on a reference, such as `bf.click({ ref: "e4" })`. A snapshot covers what's on screen unless the agent asks for the whole page, and hidden text never appears in it.

A frame from the same site is read in place, and its controls take references like any other. A frame from another site shows as one line with its address, `[frame from another site: …]`, which the agent can `open` in a tab to read and act on.

Programs run in a sandbox with no access to your files or the network, only to the browser (`upload` reads the files it's given), and each has limits on time, calls and the size of its result ([settings](settings.md#program-limits)).

## Functions

| Function | What it does |
|---|---|
| `open({ url, tab? })` | Load a page, in a new tab unless `tab` is given. Only `http` and `https`; `https://` is added when the address has no scheme |
| `snapshot({ full?, links?, tab? })` | What the page shows, with references for its controls. `full` covers the whole page, `links` adds each link's address |
| `query({ js, tab? })` | Run JavaScript on the page, out of sight of the page's own scripts, and return its result. Inside it, `ref(el)` gives an element's reference for `click` and `type` |
| `click({ ref, tab? })` | Scroll a control into view and click it with the mouse |
| `type({ ref, text, clear?, submit?, tab? })` | Click a field and type key by key. `submit` presses Enter after |
| `select({ ref, option, tab? })` | Pick a dropdown option by its text, or the start of it |
| `press({ key, tab? })` | Press Enter, Tab, Backspace, Escape, Space, an arrow key, Home or End |
| `scroll({ dy?, tab? })` | Scroll with the mouse wheel, 600 px by default; negative scrolls up |
| `upload({ ref, files, tab? })` | Attach files from your computer to a file field, given by absolute paths |
| `back({ tab? })` | Go back one page |
| `wait({ text?, ms?, tab? })` | Wait for text to appear (up to 30 s), or for a time (up to 30000 ms) |
| `tabs()`, `close({ tab })` | List or close the session's tabs. Tabs left open are closed after a while ([settings](settings.md#tabs)) |
| `settings({ ... })` | Read or change [settings](settings.md) for this session |
| `check()` | Report what pages can see of the browser, such as signs of automation |
| `park({ tab? })`, `finish()` | Bring a tab to the front for you, or close the session's tabs. With the [`session` feature](settings.md#features) |
| `requests({ tab? })`, `body({ id, tab? })` | A tab's network requests, and a response's content. With the `network` feature |
| `console()` | What pages printed to their consoles, and their errors. With the `console` feature |

`open`, `click`, `type`, `select`, `press`, `scroll`, `back`, `wait` and `upload` return where the tab is then: `{ tab, url, title }`. `tabs()` returns a list of those. A window that an action opens, such as a sign-in pop-up or a link to a new window, becomes the session's next tab. The result notes it ("t1 opened a window: t2"), and the session closes it with its other tabs. This holds in a tab handed to the person with `park` too. A window the person opens there themselves stays theirs, and the session leaves it alone.

After an action, the function waits for the page to stop changing for half a second, and at most 3 seconds. A page that never stops changing, such as one with an animation, a live counter or a ticker, returns at 3 seconds with a note that it was still changing.

`bf.help(name)` describes a function in full. `bf.batch([[name, args], ...])` runs several functions at once, `program.parallel` at a time, and returns `{ ok: result }` or `{ error: message }` for each, in order.

## Example programs

**Fill in and submit a form**

```js
const page = bf.snapshot();
// … the agent reads the references from the snapshot, then:
bf.type({ ref: "e1", text: "ada@example.com", clear: true });
bf.select({ ref: "e3", option: "Germany" });
bf.click({ ref: "e4" });
return bf.wait({ text: "Thanks" });
```

**Read a table across several pages**

```js
const rows = [];
for (const n of [1, 2, 3]) {
  bf.open({ url: `shop.example.com/items?page=${n}`, tab: "t1" });
  rows.push(...bf.query({ js: `return [...document.querySelectorAll('.item')]
    .map(i => ({ name: i.querySelector('h3').innerText, price: i.querySelector('.price').innerText }))` }));
}
return rows;
```
