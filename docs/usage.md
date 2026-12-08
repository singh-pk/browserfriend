# Usage

[← Docs](README.md)

You don't call browserfriend yourself: you ask your agent for something, and the agent uses the browser. This page explains what the agent sees and sends, so you can understand its steps and write better requests. To build browserfriend into your own project, see [Embedding](embedding.md).

- [One tool, small programs](#one-tool-small-programs)
- [Snapshots](#snapshots)
- [Functions](#functions)
- [Example programs](#example-programs)
- [Tips for your requests](#tips-for-your-requests)

## One tool, small programs

browserfriend gives the agent a single tool, `bf`. Instead of one tool call per click, the agent sends a short JavaScript program that calls `bf.<function>(...)`, filters the results in code, and returns only what it needs:

```js
bf.open({url: "news.ycombinator.com"});
return bf.query({js: `
  return [...document.querySelectorAll('.titleline > a')].slice(0, 5)
    .map(a => ({title: a.innerText, url: a.href}))`});
```

A list of flat records comes back as CSV, which takes the fewest tokens:

```csv
title,url
Show HN: …,https://…
```

Programs run in a sandbox: a separate process with no file system or network access, where only `bf` functions reach the browser. Each program has limits on time, number of calls and result size ([settings](settings.md#program-limits)).

## Snapshots

`bf.snapshot()` returns the page as a person sees it: the visible text in reading order, with each control in place as `[role: name](ref)`. Links show just `[name](ref)`. Values and states follow the name.

```text
t1 https://example.com/login "Sign in"
Sign in to Example
[textbox: Email = "ada@example.com"](e1)
[textbox: Password](e2)
[checkbox: Remember me (checked)](e3)
[button: Sign in](e4) [Forgot password?](e5)
```

The agent then acts on a ref, for example `bf.type({ref: "e2", text: "…"})` or `bf.click({ref: "e4"})`.

- By default a snapshot covers what is in view. `{full: true}` gives the whole page, and `{links: true}` adds each link's address.
- Hidden text, such as `display: none` or text only screen readers get, is left out.
- When the page shows a captcha, the agent is told, and can ask you to solve it in the browser window.

## Functions

| Function | What it does |
|---|---|
| `open({url, tab?})` | Load a URL, in a new tab unless `tab` is given |
| `snapshot({full?, links?, tab?})` | What the page shows, with refs for its controls |
| `query({js, tab?})` | Run JavaScript on the page's DOM, out of sight of the page's own scripts, and return its result |
| `click({ref, tab?})` | Scroll a control into view and click it with the mouse |
| `type({ref, text, clear?, submit?, tab?})` | Click a field and type key by key. `submit` presses Enter after |
| `select({ref, option, tab?})` | Pick a dropdown option by its text |
| `press({key, tab?})` | Press Enter, Tab, Escape, an arrow key… |
| `scroll({dy?, tab?})` | Scroll with the mouse wheel (600 px by default, negative is up) |
| `upload({ref, files, tab?})` | Put local files on a file input |
| `back({tab?})` | Go back one page |
| `wait({text?, ms?, tab?})` | Wait for text to appear (up to 30 s), or for a time |
| `tabs()`, `close({tab})` | List or close the session's tabs |
| `settings({...})` | Read or change [settings](settings.md) for this session |
| `check()` | Report what pages can see of the browser (webdriver, headless signs, and more) |
| `park({tab?})`, `finish()` | Hand a tab to you, such as to sign in, or close the session's tabs. Only with `features.session` ([settings](settings.md#features)). |
| `requests({tab?})`, `body({id, tab?})` | The tab's network requests, and a response's body. Only with `features.network`. |
| `console()` | What pages printed to their consoles, and their uncaught errors. Only with `features.console`. |

`bf.help(name)` returns a function's full description. `bf.batch([[name, args], ...])` runs several reads at once.

## Example programs

**Fill in and submit a form**

```js
const page = bf.snapshot();
// … the agent reads the refs from the snapshot, then:
bf.type({ref: "e1", text: "ada@example.com", clear: true});
bf.select({ref: "e3", option: "Germany"});
bf.click({ref: "e4"});
return bf.wait({text: "Thanks"});
```

**Read a table from several pages**

```js
const rows = [];
for (const n of [1, 2, 3]) {
  bf.open({url: `shop.example.com/items?page=${n}`, tab: "t1"});
  rows.push(...bf.query({js: `return [...document.querySelectorAll('.item')]
    .map(i => ({name: i.querySelector('h3').innerText, price: i.querySelector('.price').innerText}))`}));
}
return rows;
```

**Read two pages at once**

```js
return bf.batch([["snapshot", {tab: "t1"}], ["snapshot", {tab: "t2"}]]);
```

## Tips for your requests

- **Sign in once yourself.** The first time a site needs a login, sign in in the browserfriend window. `browserfriend start https://site.example/login` opens it for you. The session is kept in the browser's profile, so later requests run signed in.
- **Say what you want back.** "List the name and price of each laptop under $1000" makes the agent return just that.
- **Need speed instead of human pace?** Ask the agent to set `timing.pace` to 0 for the session, or set it in [settings](settings.md).
