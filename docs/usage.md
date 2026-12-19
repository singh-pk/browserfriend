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
- [Saved programs](#saved-programs)
- [From a shell](#from-a-shell)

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

For a site that signs you out often, save the sign-in instead, and your agent signs in itself without ever seeing the password:

```sh
npx browserfriend password add bank.com
```

It asks for the username and password, and keeps them in your computer's keychain: the macOS Keychain, the Windows Credential Manager, or the keyring on Linux. Your agent types them with `type({ ref, saved: "password" })`. browserfriend types a saved password only into a password field on that site's own pages, so a look-alike site gets nothing, and cuts it from anything the agent reads back. `password list` shows the sites saved, and `password remove bank.com` removes one. To pipe them from your password manager, give the username and password a line each on standard input.

## When it needs you

When a captcha asks you to tick "Verify you are human" or "I'm not a robot", your agent clicks the box itself, the way you would. Picture puzzles are always left to you: your agent is told, and it can ask you to solve one in the browser window. browserfriend then waits longer between page loads on that site. If you'd rather solve every captcha yourself, set [`captchas`](settings.md#captchas) to `person`.

With the [`session` feature](settings.md#features) turned on, your agent can also bring a tab to the front for you, for a captcha, a sign-in or anything else it needs a person for. That tab stays open after the session ends, so you can finish in your own time.

When a page opens a dialog, browserfriend answers it so the page doesn't freeze, and tells your agent what it said. An alert is acknowledged. A confirmation, a prompt or a "leave site?" question is declined, so nothing is agreed to on your behalf.

## Speed

browserfriend clicks, scrolls and types at a person's pace, because that is what sites expect. When speed matters more, ask your agent to "set the pace to 0 for this session", or set it for good in [settings](settings.md#pace). At pace 0 it's about as fast as other browser MCP servers, but sites that watch behaviour may notice.

## What your agent sees

browserfriend gives your agent one tool, `bf`. Rather than one call per click, your agent writes a short JavaScript program that calls `bf` functions, filters what it finds, and returns only what you asked for:

```js
bf.open({ url: "news.ycombinator.com" });
return bf.query({ js: `
  return [...document.querySelectorAll('.titleline > a')].slice(0, 5)
    .map(a => ({ title: a.innerText, url: a.href }))` });
```

A list of records with the same plain fields comes back as CSV, the most compact form for a model to read:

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

Frames and shadow DOM are read in place, including frames from other sites (an embedded form or a payment field) and closed shadow roots. A control in a frame from another site has a reference that starts with its frame's, such as `e4.e2`, and the agent uses it like any other. An ad's frame, a frame that shows nothing and a frame nested too deeply show as one line with their address instead, `[frame from another site: …]`, which the agent can `open` in a tab.

Programs run in a sandbox with no access to your files or the network, only to the browser (`upload` reads the files it's given), and each has limits on time, calls and the size of its result ([settings](settings.md#program-limits)).

## Functions

| Function | What it does |
|---|---|
| `open({ url, tab? })` | Load a page in `tab`, or else in a new tab, which is a window of its own by default ([`tabs.open`](settings.md#tabs)). Only `http` and `https`; `https://` is added when the address has no scheme |
| `snapshot({ full?, links?, tab? })` | What the page shows, with references for its controls. `full` covers the whole page, `links` adds each link's address |
| `query({ js, frame?, tab? })` | Run JavaScript on the page, out of sight of the page's own scripts, and return its result. Inside it, `ref(el)` gives an element's reference for `click` and `type`, `deep(css)` finds matches inside shadow roots too (closed ones included), and `shadow(el)` gives an element's shadow root. Give `frame`, a frame's reference from a snapshot, to run it inside that frame, even one from another site |
| `click({ ref, tab? })` | Scroll a control into view and click it with the mouse. Like a person, it first gives what the page last showed a moment's look ([`timing.look_ms`](settings.md#pace)), and a link or a form's submit button waits out the [site's gap](settings.md#per-site-pacing) |
| `type({ ref, text, clear?, submit?, tab? })` | Click a field and type key by key. `submit` presses Enter after. `saved: "username"` or `"password"` in place of `text` types a [saved sign-in](#signing-in) |
| `select({ ref, option, tab? })` | Pick a dropdown option by its text, or the start of it |
| `press({ key, tab? })` | Press Enter, Tab, Backspace, Escape, Space, an arrow key, Home or End |
| `find({ text?, regex?, around?, scroll?, max?, links?, tab? })` | The lines of the page that hold `text` (in any case) or match `regex`, with their references: far smaller than a snapshot. With `scroll`, it scrolls down a screen at a time, as you'd read, until a line matches or the page ends, so one call works through an endless feed. `around` adds lines before and after each match, `max` caps the screens (30). A line longer than 400 characters comes back as the words around each match, with … where text was left out |
| `scroll({ dy?, tab? })` | Scroll with the mouse wheel where the mouse is, 600 px by default; negative scrolls up. Each scroll first skims what shows, as a person would (`timing.skim_ms`). Returns how far it `moved`, whether the page `grew` (loaded more) and whether it reached the `end`, waiting a moment at the bottom for more to load |
| `next({ tab? })` | Click the page's next-page link, or its Load more or Show more button, the way you would. It first gives the page the few seconds a person would spend looking it over ([`timing.look_ms`](settings.md#pace)), and waits out the site's gap. Returns `found: false` when there is none, as on the last page, so a program can loop until the end. It skips a disabled Next and a slideshow's next-slide arrow |
| `save({ name, description, code })` | Keep a program that worked, so any later program can call it as `bf.<name>(args)`, in this session or the next. See [Saved programs](#saved-programs) |
| `upload({ ref, files, tab? })` | Attach files from your computer to a file field, given by absolute paths |
| `back({ tab? })` | Go back one page |
| `wait({ text?, ms?, tab? })` | Wait for text to appear (up to 30 s), or for a time (up to 30000 ms) |
| `tabs()`, `close({ tab })` | List or close the session's tabs. Tabs left open are closed after a while ([settings](settings.md#tabs)) |
| `settings({ ... })` | Read or change [settings](settings.md) for this session |
| `check()` | Report what pages can see of the browser, such as signs of automation |
| `park({ tab? })`, `finish()` | Bring a tab to the front for you, or close the session's tabs. With the [`session` feature](settings.md#features) |
| `requests({ tab? })`, `body({ id, tab? })` | A tab's network requests, and a response's content. With the `network` feature |
| `console()` | What pages printed to their consoles, and their errors. With the `console` feature |

`open`, `back`, `wait` and `upload` return where the tab is then: `{ tab, url, title }`. `click`, `type`, `select` and `press` add `changed`, the lines the action added to the page, such as a cart count that went up, an error under a field or new results, so the agent often needs no snapshot to see what happened. They leave it empty when the page moved to another address. `next` adds `found` and the `label` of what it clicked. `scroll` adds `moved`, `grew` and `end`, and `find` returns `{ tab, url, title, matches, scrolls, end }`. `tabs()` returns a list of those. A window that an action opens, such as a sign-in pop-up or a link to a new window, becomes the session's next tab. The result notes it ("t1 opened a window: t2"), and the session closes it with its other tabs. This holds in a tab handed to the person with `park` too. A window the person opens there themselves stays theirs, and the session leaves it alone.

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

**Find a post in an endless feed**

```js
bf.open({ url: "social.example.com/feed" });
return bf.find({ text: "@quillon", scroll: true }).matches;
```

**Collect an endless list, scrolling like a person**

```js
const seen = new Set();
for (let i = 0; i < 40; i++) {
  for (const name of bf.query({ js: `return [...document.querySelectorAll('article h3')].map(h => h.innerText)` })) seen.add(name);
  if (bf.scroll({ dy: 700 }).end) break;
}
return [...seen];
```

**Read a table across every page**

```js
const rows = [];
bf.open({ url: "shop.example.com/items" });
do {
  rows.push(...bf.query({ js: `return [...document.querySelectorAll('.item')]
    .map(i => ({ name: i.querySelector('h3').innerText, price: i.querySelector('.price').innerText }))` }));
} while (bf.next().found && rows.length < 500);
return rows;
```

## Saved programs

When a program works, your agent can keep it with `save`, and call it again later in one step instead of working it out again:

```js
bf.save({
  name: "order_status",
  description: "the status of an order on shop.example.com; args: { order }",
  code: `bf.open({ url: "shop.example.com/orders/" + args.order });
         return bf.find({ text: "Status" }).matches;`,
});
// later, in this session or another:
return bf.order_status({ order: "1042" });
```

Each program is a file in the `programs` folder of browserfriend's home (`~/.browserfriend/programs/order_status.js`): a first line with its description, then its code. They stay on your computer. You can read, change or delete them there, or add your own. The tool's description lists them for every new session, so your agent knows what's there, and `bf.help("order_status")` shows one's code. A saved program runs inside the program that calls it, in the same sandbox and under the same limits, and it can call any function, including other saved programs. Saving a name again replaces it, and saving it with empty `code` deletes it.

## From a shell

You can run a program yourself, without an agent, the way your agent would. browserfriend prints what it returns:

```sh
npx browserfriend run -e 'bf.open({ url: "news.ycombinator.com" }); return bf.query({ js: `return [...document.querySelectorAll(".titleline > a")].slice(0, 3).map(a => a.innerText)` })'
npx browserfriend run program.js        # a program in a file
cat program.js | npx browserfriend run -  # or on standard input
```

It uses the same browser, profile and settings as your agent, so your sign-ins and saved programs work too, as in `npx browserfriend run -e 'return bf.order_status({ order: "1042" })'`. Messages along the way, such as a page asking for you, go to standard error. If the program fails, the error goes there too and `run` exits with status 1, so a script can tell.

Each `run` goes on where the last one stopped: in the same tabs, on the same current tab, with each site's pacing kept. So a script can open a page in one step and read or click in the next, the way your agent works through a task:

```sh
npx browserfriend run -e 'bf.open({ url: "news.ycombinator.com" })'
npx browserfriend run -e 'return bf.snapshot()'   # the page the last run opened
```

The first `run` starts a small background process that keeps the session. It ends, closing its tabs, after `tabs.idle_minutes` with no `run` (10 by default), or when you run `npx browserfriend stop`, which closes the browser too. Pressing Ctrl-C ends the program that's running, and the next `run` can start straight away. To run one program in a session of its own that ends with it, add `--once`.

For an agent that has only a shell, `npx browserfriend skill` prints a guide to all of this and every function, and `npx browserfriend skill install` adds a skill that points the agent to it ([install](install.md#as-a-skill-for-agents-with-only-a-shell)). `npx browserfriend version` prints the version, and `npx browserfriend help` lists every command.

