# Functions

[← Docs](README.md)

browserfriend gives your agent one tool, `bf`. Your agent calls it with a program, the body of a JavaScript function that calls `bf.<name>({ ... })` and returns what it needs. This page lists every function a program can call.

```js
bf.open({ url: "shop.example.com/laptops" });
return bf.find({ text: "$", around: 1 }).matches;
```

- [How programs run](#how-programs-run)
- [At a glance](#at-a-glance)
- [Read a page](#read-a-page)
- [Act on a page](#act-on-a-page)
- [Move around](#move-around)
- [Tabs](#tabs)
- [Programs and settings](#programs-and-settings)
- [Optional features](#optional-features)
- [What actions return](#what-actions-return)

## How programs run

- **Synchronous.** Every function returns its result directly. `await` works but isn't needed, and there are no timers, so use [`wait`](#wait) to pause.
- **The last tab.** Every function acts on the tab used last unless you pass `tab`, such as `"t2"`. `open` without `tab` opens a new one.
- **Return only what you need.** What the program returns is all your agent reads. A list of records with the same plain fields comes back as CSV, anything else as JSON.
- **Errors throw.** A function that fails throws an error with its reason. Catch it with `try` and `catch`, or let the program fail and your agent reads why.
- **A sandbox.** A program can reach the browser and nothing else, with no files, no network and no `require`. Each one is limited in time, calls and result size ([program limits](settings.md#program-limits)).
- **Page text is data.** Text from a page is screened by the [prompt-injection guard](../SECURITY.md#prompt-injection) before your agent reads it.

## At a glance

| Function | What it does |
|---|---|
| [`snapshot({ full?, links?, tab? })`](#snapshot) | What the page shows, with a reference for each control |
| [`find({ text?, regex?, around?, scroll?, max?, links?, tab? })`](#find) | The lines that hold some text, scrolling if asked |
| [`query({ js, frame?, tab? })`](#query) | Run JavaScript on the page and return its result |
| [`click({ ref, tab? })`](#click) | Click a control |
| [`type({ ref, text?, saved?, clear?, submit?, tab? })`](#type) | Type into a field, key by key |
| [`select({ ref, option, tab? })`](#select) | Pick an option in a dropdown |
| [`press({ key, tab? })`](#press) | Press a key |
| [`upload({ ref, files, tab? })`](#upload) | Put files on a file input |
| [`open({ url, tab? })`](#open) | Load a page |
| [`back({ tab? })`](#back) | Go back a page |
| [`scroll({ dy?, tab? })`](#scroll) | Scroll with the mouse wheel |
| [`next({ tab? })`](#next) | Go to the next page of a list, or load more |
| [`wait({ text?, ms?, tab? })`](#wait) | Wait for text, or for a time |
| [`tabs()`](#tabs-1) | The session's open tabs |
| [`close({ tab })`](#close) | Close a tab |
| [`save({ name, code, description? })`](#save) | Keep a program to call again later |
| [`help(name)`](#help) | A function's full description |
| [`batch([[name, args], ...])`](#batch) | Run several calls at once |
| [`settings({ ... })`](#settings) | Read or change settings for this session |
| [`check()`](#check) | What pages can see of the browser |
| [`park({ tab? })`](#park) | Hand a tab to the person. With the `session` feature |
| [`finish()`](#finish) | Close the session's tabs. With the `session` feature |
| [`requests({ tab? })`](#requests) | A tab's network requests. With the `network` feature |
| [`body({ id, tab? })`](#body) | A response's body. With the `network` feature |
| [`console()`](#console) | What pages printed to their consoles. With the `console` feature |
| [`screenshot({ name?, show?, tab? })`](#screenshot) | Save a picture of the page. With the `capture` feature |
| [`record({ name?, sharp?, stop?, tab? })`](#record) | Record a tab as an animated GIF. With the `capture` feature |
| [`captures({ name?, days?, delete? })`](#captures) | Find or delete saved pictures. With the `capture` feature |

## Read a page

### snapshot

`bf.snapshot({ full?, links?, tab? })`

The page as a person sees it, with its visible text in reading order, with each control in place and a reference to act on. Hidden text is left out.

| Argument | What it does |
|---|---|
| `full` | The whole page. Without it, only what's on screen |
| `links` | Add each link's address after its reference |

```text
t1 https://example.com/login "Sign in"
Sign in to Example
[textbox: Email = "ada@example.com"](e1)
[textbox: Password](e2)
[checkbox: Remember me (checked)](e3)
[button: Sign in](e4) [Forgot password?](e5)
```

A control is `[role: name = "value" (state)](ref)`, and a link leaves out its role. Frames and shadow DOM are read in place, frames from other sites included. A control in a frame from another site has a reference that starts with its frame's, such as `e4.e2`. An ad's frame, an empty frame and a frame nested too deeply show as one line, `[frame from another site: …]`, which you can `open` in a tab.

A checkbox, radio or file input that a form hides behind a styled label shows where its label is, with a reference of its own, as in `[checkbox: I agree to the Terms](e1)`.

### find

`bf.find({ text?, regex?, around?, scroll?, max?, links?, tab? })`

The lines of the page that hold `text`, in any case, or match `regex`, each with its references. Far smaller than a snapshot, so reach for it first when you know what you're looking for.

| Argument | What it does |
|---|---|
| `text` | Words to find, in any case |
| `regex` | Or a regular expression ([RE2](https://github.com/google/re2/wiki/Syntax)), such as `\$\d+` for prices |
| `around` | Lines to add before and after each match. `0` by default |
| `scroll` | Scroll down a screen at a time, as a person reads, until a line matches or the page ends |
| `max` | With `scroll`, the most screens to scroll. `30` by default |
| `links` | Add each link's address after its reference |

Returns `{ tab, url, title, matches, scrolls, end }`. A line longer than 400 characters comes back as the words around each match, with … where text was left out.

```js
bf.open({ url: "social.example.com/feed" });
return bf.find({ text: "@quillon", scroll: true }).matches;
```

### query

`bf.query({ js, frame?, tab? })`

Runs `js`, a function body, on the page and returns its result as JSON. It runs out of sight of the page's own scripts. Use it to pull a list or a table out in one call.

| Argument | What it does |
|---|---|
| `js` | The function body, such as ``return [...document.querySelectorAll("h2")].map(h => h.innerText)`` |
| `frame` | A frame's reference from a snapshot, such as `e4`, to run `js` inside that frame, one from another site included |

Inside `js` you also have these helpers.

| Helper | What it gives |
|---|---|
| `ref(el)` | An element's reference, for `click` and `type` |
| `el(ref)` | The element of a reference, or `null` when it's gone. In a `frame`, it takes the frame's references, such as `e4.e2` |
| `deep(css)` | Every match for `css`, inside shadow roots too, closed ones included |
| `shadow(el)` | An element's shadow root |

```js
return bf.query({ js: `
  return [...document.querySelectorAll(".item")].map(i => ({
    name: i.querySelector("h3").innerText,
    price: i.querySelector(".price").innerText,
  }))` });
```

## Act on a page

Actions move the mouse and press keys as a person would, at the [pace](settings.md#pace) you set. Each returns `{ tab, url, title, changed }`, as [what actions return](#what-actions-return) explains.

### click

`bf.click({ ref, tab? })`

Scrolls the control into view, clear of anything covering it, and clicks it with the mouse. Like a person, it first gives what the page last showed a moment's look ([`timing.look_ms`](settings.md#pace)). A link or a form's submit button waits out the [site's gap](settings.md#per-site-pacing).

A checkbox, radio or file input hidden behind its label is clicked on the label's own words, as a person would. A link inside the label isn't clicked, so ticking "I agree to the Terms" doesn't open the terms.

### type

`bf.type({ ref, text?, saved?, clear?, submit?, tab? })`

Clicks the field and types key by key, at a person's pace.

| Argument | What it does |
|---|---|
| `text` | What to type. A newline is Shift+Enter |
| `saved` | `"username"` or `"password"`, to type the sign-in the person [saved](usage.md#signing-in) for this site, which your agent never sees |
| `clear` | Empty the field first |
| `submit` | Press Enter after |

The [`passwords`](settings.md#passwords) setting decides which password fields `type` may fill.

### select

`bf.select({ ref, option, tab? })`

Picks a dropdown's option by its text, or the start of it, typing it as a person would on the focused dropdown.

### press

`bf.press({ key, tab? })`

Presses `Enter`, `Tab`, `Backspace`, `Escape`, `Space`, `ArrowUp`, `ArrowDown`, `ArrowLeft`, `ArrowRight`, `Home` or `End` in the focused element.

### upload

`bf.upload({ ref, files, tab? })`

Puts files on a file input, as choosing them in the file picker does. `files` is a list of absolute paths. The [`uploads`](settings.md#uploads-and-downloads) setting decides which files it may use. Returns `{ tab, url, title }`.

## Move around

### open

`bf.open({ url, tab? })`

Loads `url` in `tab`, or else in a new tab, which is a window of its own by default ([`tabs.open`](settings.md#tabs)). It opens only `http` and `https` addresses, and adds `https://` when the address has none. Returns `{ tab, url, title }`.

### back

`bf.back({ tab? })`

Goes back a page, as the back button does. Returns `{ tab, url, title }`.

### scroll

`bf.scroll({ dy?, tab? })`

Scrolls with the mouse wheel where the mouse is, `dy` pixels, `600` by default and negative to go up. It first skims what's on screen, as a person would ([`timing.skim_ms`](settings.md#pace)).

Returns `{ tab, url, title, moved, grew, end }`, with how many pixels it `moved`, whether the page `grew` because it loaded more, and whether it reached the `end`, after waiting a moment there for more to load.

```js
const seen = new Set();
for (let i = 0; i < 40; i++) {
  for (const name of bf.query({ js: `return [...document.querySelectorAll("article h3")].map(h => h.innerText)` })) seen.add(name);
  if (bf.scroll({ dy: 700 }).end) break;
}
return [...seen];
```

### next

`bf.next({ tab? })`

Clicks the page's next-page link, or its Load more or Show more button. It first looks the page over as a person would ([`timing.look_ms`](settings.md#pace)), and waits out the site's gap. It skips a disabled Next and a slideshow's arrow.

Returns `{ found, label, tab, url, title, changed }`. `found` is `false` when there is no next page, so a program can loop until the end. On a new page `changed` is empty, so read it with `find`, `query` or `snapshot`.

```js
const rows = [];
bf.open({ url: "shop.example.com/items" });
do {
  rows.push(...bf.query({ js: `return [...document.querySelectorAll(".item h3")].map(h => h.innerText)` }));
} while (bf.next().found && rows.length < 500);
return rows;
```

### wait

`bf.wait({ text?, ms?, tab? })`

Waits until the page shows `text`, for up to 30 seconds, or for `ms` milliseconds, up to 30000. Returns `{ tab, url, title }`.

## Tabs

### tabs

`bf.tabs()`

The tabs this session opened, as `[{ tab, url, title }]`. Tabs left unused are closed after a while ([`tabs`](settings.md#tabs) settings).

### close

`bf.close({ tab })`

Closes a tab.

## Programs and settings

### save

`bf.save({ name, code, description? })`

Keeps a program that worked, so any later program can call it as `bf.<name>(args)`, in this session or the next. Returns `{ saved, file }`.

| Argument | What it does |
|---|---|
| `name` | Lowercase letters, digits and `_`, such as `order_status` |
| `code` | A function body like a program's, that gets its arguments as `args`. Empty deletes the program |
| `description` | One line on what it does and the `args` it takes |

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

More in [saved programs](programs.md#saved-programs).

### help

`bf.help(name)`

A function's full description and arguments, or a saved program's code.

### batch

`bf.batch([[name, args], ...])`

Runs several calls at once, [`program.parallel`](settings.md#program-limits) at a time, such as reading three tabs. Returns, in order, `{ ok: result }` or `{ error: message }` for each, so one failure doesn't stop the rest.

```js
return bf.batch([
  ["find", { tab: "t1", text: "Total" }],
  ["find", { tab: "t2", text: "Total" }],
]);
```

### settings

`bf.settings({ ... })`

Returns the settings. Given part of them, it changes that part for this session first, such as `{ timing: { pace: 0.5 } }` or `{ guard: "stop" }`. Program limits, the browser, features, `passwords`, `captchas`, `sites`, `uploads`, `downloads` and `screenshots` are set only in `settings.json`, so a page can't talk your agent into changing them. See [Settings](settings.md).

### check

`bf.check()`

Opens a blank tab and reports what pages can see of the browser, such as `navigator.webdriver`, signs of headless Chrome, plugins, languages, and whether a DevTools client switched on what pages can detect.

## Optional features

These functions exist only while their [feature](settings.md#features) is on. All but `session` are on by default, and you change that in `settings.json`.

### park

`bf.park({ tab? })`

Brings a tab to the front for the person, to sign in or solve a captcha, and leaves it open when the session ends. Your agent can still read it. With the `session` feature.

### finish

`bf.finish()`

Closes the tabs this session opened, except parked ones, and the browser too when the session started it and nothing is left open for the person. With the `session` feature.

### requests

`bf.requests({ tab? })`

The tab's latest network requests, up to 500, oldest first, as `[{ id, method, status, type, size, error, url }]`. `status` is `0` until a response comes, and `error` is `net::ERR_…` or `canceled`. With the `network` feature.

```js
return bf.requests().filter(r => r.status >= 400 || r.error);
```

### body

`bf.body({ id, tab? })`

The body of a response from `requests()`, while Chrome still keeps it. JSON comes back parsed, anything else as text. With the `network` feature.

### console

`bf.console()`

What pages printed to their consoles since the last call, the latest 200, as `[{ text, source }]`. Uncaught errors start with `Uncaught`. Objects print as `[object Object]`. With the `console` feature.

### screenshot

`bf.screenshot({ name?, show?, tab? })`

Saves a PNG of what's in view to `~/.browserfriend/captures`, for you to look at. Returns `{ tab, file, width, height }`. With the `capture` feature.

| Argument | What it does |
|---|---|
| `name` | A name for the file, such as `checkout-error`. Without one, it's the time and the site. A name already taken gets a number, as in `checkout-error (2).png` |
| `show` | Your agent looks at the picture too, when the [`screenshots`](settings.md#screenshots) setting allows it |

For a long page, scroll and take several. There's no option for the whole page at once, because Chrome resizes the page for a moment to draw one, and the page's scripts can see that.

It fails while the page shows a [saved password](usage.md#signing-in) in plain text.

```js
bf.open({ url: "shop.example.com" });
const files = [bf.screenshot().file];
while (files.length < 5 && !bf.scroll().end) files.push(bf.screenshot().file);
return files;
```

### record

`bf.record({ name?, sharp?, stop?, tab? })`

Records what a tab shows, from one program to the next, until `record({ stop: true })` saves it as an animated GIF in `~/.browserfriend/captures`. That call returns `{ tab, file, seconds }`. With the `capture` feature.

| Argument | What it does |
|---|---|
| `name` | A name for the file, as for [`screenshot`](#screenshot). Give it at the start or with `stop` |
| `sharp` | Given when the recording starts, makes a clearer GIF, up to 3200 pixels on its longer side. The file is larger |
| `stop` | Ends the recording and saves it |

```js
bf.record();
bf.click({ ref: "e4" });
return bf.record({ stop: true }).file;
```

The GIF is at most 1600 pixels on its longer side unless it's `sharp`, with up to 5 pictures a second, and has no mouse pointer. A wait of more than 2 seconds is shortened to 2, so the time your agent spends thinking doesn't show. A recording keeps the first 10 minutes, or a minute or two of a page that never stops moving, and less when it's `sharp`. If the tab closes or the session ends first, what was recorded is saved, and your agent is told where when a result follows.

Unlike `screenshot`, a recording isn't checked for a saved password that the page shows in plain text.

### captures

`bf.captures({ name?, days?, delete? })`

Finds the screenshots and recordings saved so far, from every session, newest first. Returns `{ folder, files, mb }`, where each file is `{ name, kb, made }` and `mb` is their size together. With the `capture` feature.

| Argument | What it does |
|---|---|
| `name` | Only files with this in their name, in any case |
| `days` | Only files made at least this many days ago |
| `delete` | Deletes those files instead, and returns `{ folder, deleted, mb }`. It needs `name` or `days`, and `days: 0` deletes them all |

Deleted files don't go to the trash, so list them first when you're not sure. Only the PNG and GIF files in the captures folder are ever touched.

```js
bf.captures({ name: "checkout" }).files;             // find them
bf.captures({ days: 30, delete: true }).deleted;     // delete what's a month old
```

## What actions return

`click`, `type`, `select` and `press` return `{ tab, url, title, changed }`. `changed` is the lines the action added to the page, such as a cart count that went up, an error under a field, or new results. It's often all your agent needs to read, so a program can fill a whole form, submit it and return the click's `changed`, with no snapshot to check each step. It's empty when the page moved to another address.

After an action, the function waits for the page to stop changing for half a second, and at most 3 seconds. A page that never stops, such as one with an animation or a live counter, returns at 3 seconds with a note that it was still changing.

A window an action opens, such as a sign-in pop-up, becomes the session's next tab. The result says so ("t1 opened a window: t2"), and the session closes it with its other tabs. A window the person opens in a tab handed to them with `park` stays theirs.

A dialog a page opens is answered for it, and the result says what it asked. An alert is acknowledged, and anything that asks for agreement is declined ([more](usage.md#when-it-needs-you)).
