# Writing programs

[← Docs](README.md)

Your agent drives the browser with short JavaScript programs. Here's how they're built, so you can follow along or write your own.

- [A first program](#a-first-program)
- [Reading a page](#reading-a-page)
- [Acting on a page](#acting-on-a-page)
- [Recipes](#recipes)
- [Saved programs](#saved-programs)
- [Errors and limits](#errors-and-limits)

## A first program

A program is the body of a JavaScript function. It calls `bf.<name>({ ... })` and returns what it needs.

```js
bf.open({ url: "news.ycombinator.com" });
return bf.query({ js: `
  return [...document.querySelectorAll(".titleline > a")].slice(0, 5)
    .map(a => ({ title: a.innerText, url: a.href }))` });
```

What it returns is all your agent reads. A list of records with the same plain fields comes back as CSV, the most compact form for a model to read, and anything else as JSON.

```csv
title,url
Show HN: …,https://…
```

Three things make programs simple to write.

- **Every function returns its result directly.** There's no `await` to remember, though it works if you write it.
- **Every function acts on the tab used last**, unless you pass `tab`, such as `"t2"`. `open` without a `tab` opens a new one.
- **Plain loops work.** Scroll a feed or page through a list in one program, instead of one call each.

## Reading a page

There are three ways to read a page. Pick the smallest one that answers the question.

| Use | When | What comes back |
|---|---|---|
| [`find`](functions.md#find) | You know words to look for, such as a price or a name | Only the lines that match, with references. Far smaller than a snapshot |
| [`query`](functions.md#query) | You want a list or a table out of the page | Whatever your JavaScript returns, such as an array of records |
| [`snapshot`](functions.md#snapshot) | You don't know the page yet, or need references to click | The visible text in reading order, with each control in place |

A snapshot looks like this. Each control has a reference, such as `e4`, to act on.

```text
t1 https://example.com/login "Sign in"
Sign in to Example
[textbox: Email = "ada@example.com"](e1)
[textbox: Password](e2)
[checkbox: Remember me (checked)](e3)
[button: Sign in](e4) [Forgot password?](e5)
```

A snapshot covers what's on screen unless you pass `full: true`, and text the page hides from people never appears in it. Inside `query`, `ref(el)` gives an element's reference, so you can find a control with CSS and then click it. `el(ref)` does the reverse, giving the element of a reference.

## Acting on a page

[`click`](functions.md#click), [`type`](functions.md#type), [`select`](functions.md#select) and [`press`](functions.md#press) act like a person, with a mouse path, a pause and key-by-key typing. Each one returns `changed`, the lines the action added to the page, such as an error under a field or a cart count that went up.

So a program can fill in a whole form, submit it and check the result without taking another snapshot.

```js
bf.type({ ref: "e1", text: "ada@example.com", clear: true });
bf.select({ ref: "e3", option: "Germany" });
return bf.click({ ref: "e4" }).changed;
```

After each action, browserfriend waits for the page to settle, up to 3 seconds. To wait for something slower, use [`wait`](functions.md#wait) with the text you expect.

## Recipes

**Sign in with a saved password.** The person saves it once with `browserfriend password add`, and your agent never sees it.

```js
bf.open({ url: "bank.com/login" });
bf.type({ ref: "e1", saved: "username" });
bf.type({ ref: "e2", saved: "password", submit: true });
return bf.wait({ text: "Accounts" });
```

**Find a post in an endless feed.** `find` with `scroll` reads down a screen at a time until the text shows.

```js
bf.open({ url: "social.example.com/feed" });
return bf.find({ text: "@quillon", scroll: true }).matches;
```

**Collect an endless list.** Read what's on screen, scroll, and stop at the end.

```js
const seen = new Set();
for (let i = 0; i < 40; i++) {
  const names = bf.query({ js: `return [...document.querySelectorAll("article h3")].map(h => h.innerText)` });
  names.forEach((name) => seen.add(name));
  if (bf.scroll({ dy: 700 }).end) break;
}
return [...seen];
```

**Read a table across every page.** `next` clicks the next-page link, and says `found: false` on the last page.

```js
const rows = [];
bf.open({ url: "shop.example.com/items" });
do {
  rows.push(...bf.query({ js: `return [...document.querySelectorAll(".item")].map(i => ({
    name: i.querySelector("h3").innerText,
    price: i.querySelector(".price").innerText,
  }))` }));
} while (bf.next().found && rows.length < 500);
return rows;
```

**Compare several pages at once.** Open each in its own tab, then read them together with `batch`.

```js
const a = bf.open({ url: "shop.example.com/laptop-a" }).tab;
const b = bf.open({ url: "shop.example.com/laptop-b" }).tab;
return bf.batch([
  ["find", { tab: a, text: "Price" }],
  ["find", { tab: b, text: "Price" }],
]);
```

## Saved programs

When a program works, your agent can keep it with `save`, and run it again later in one step instead of working it out again.

```js
bf.save({
  name: "order_status",
  description: "the status of an order on shop.example.com, args { order }",
  code: `bf.open({ url: "shop.example.com/orders/" + args.order });
         return bf.find({ text: "Status" }).matches;`,
});
```

Any later program, in this session or the next, calls it like a built-in function.

```js
return bf.order_status({ order: "1042" });
```

How saved programs work.

- **They're files on your computer**, such as `~/.browserfriend/programs/order_status.js`, with the description on the first line and the code after it. You can read, change or delete them there, or add your own.
- **Your agent knows them.** The tool's description lists them at the start of every session, and `bf.help("order_status")` shows one's code.
- **They run inside the program that calls them**, in the same sandbox and under the same limits, and can call any function, other saved programs included.
- **Saving a name again replaces it.** Saving it with empty `code` deletes it.

## Errors and limits

A function that fails throws an error with its reason. Let it fail and your agent reads why, or catch it to try something else.

```js
try {
  bf.click({ ref: "e9" });
} catch (error) {
  return "No button: " + error.message;
}
```

Programs run in a sandbox. They reach the browser and nothing else, so no files, no network and no `require`. [`upload`](functions.md#upload) is the one exception, putting files you name on a page's file input.

Each program has limits on how long it runs, how many functions it calls and how large its result is. The defaults are 2 minutes, 100 calls and 100 KB, and you can change them in [program limits](settings.md#program-limits).
