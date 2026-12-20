# Quickstart

[← Docs](README.md)

Add browserfriend to your AI app, check that it works, and have your agent read its first page.

## Before you start

You need three things.

- An AI app that supports MCP servers, such as Claude Code, Codex, Cursor, VS Code or Claude Desktop.
- Chrome, Edge, Brave or Chromium, on macOS, Linux or Windows.
- [Node](https://nodejs.org) 18 or later, for `npx`.

## 1. Add browserfriend to your app

```sh
npx browserfriend setup
```

It finds the AI apps on your computer and adds browserfriend to each one. Claude Code and Codex get the plugin. Cursor, VS Code, Claude Desktop, Windsurf and Gemini CLI get an MCP server entry. Restart your app afterwards.

> [!TIP]
> To add it to one app by hand, or to use Go instead of Node, see [Install](install.md).

## 2. Check it

```sh
npx browserfriend doctor
```

Every line should start with ✓ or ·. A line marked ✗ says what to fix.

```text
✓ browserfriend 0.2.15
✓ settings: the defaults (no ~/.browserfriend/settings.json)
✓ browser: /usr/bin/google-chrome (Google Chrome 159.0.8154.112)
✓ Node v24.23.0, for npx and the plugins
✓ Claude Code: has browserfriend
· Codex: found, without browserfriend
· to add it: browserfriend setup codex
```

## 3. Ask your agent for something

Ask your agent in your AI app.

> Use browserfriend to open news.ycombinator.com and list the top 5 stories with their links.

A Chrome window opens on its own profile, apart from your everyday browser. Your agent sends browserfriend one short program, and gets back only the answer.

```js
bf.open({ url: "news.ycombinator.com" });
return bf.query({ js: `
  return [...document.querySelectorAll('.titleline > a')].slice(0, 5)
    .map(a => ({ title: a.innerText, url: a.href }))` });
```

```csv
title,url
Show HN: …,https://…
```

That's the whole loop. You ask in plain words, your agent writes a program, browserfriend runs it in the browser at a person's pace, and the result comes back small.

## 4. Sign in to a site you use

browserfriend's browser keeps its sign-ins between sessions. Open it on a site's sign-in page and sign in yourself.

```sh
npx browserfriend start https://github.com/login
```

From then on, your agent is signed in there too. To let it sign in by itself without ever seeing the password, save the sign-in in your keychain with `npx browserfriend password add github.com` ([more](usage.md#signing-in)).

## If something doesn't work

| What you see | What to do |
|---|---|
| Your agent says it has no browser tool | Restart the AI app. If that doesn't help, run `npx browserfriend doctor` |
| `doctor` says no browser was found | Install Chrome, or name your browser in [`browser.executable`](settings.md#browser) |
| A site shows a picture captcha | Your agent asks you to solve it. Do it in browserfriend's window ([captchas](usage.md#when-it-needs-you)) |
| It's slower than you'd like | Ask your agent to "set the pace to 0 for this session" ([pace](settings.md#pace)) |

## Next steps

- [Working with your agent](usage.md) shows how to ask for what you want, and how sign-ins and captchas work.
- [Writing programs](programs.md) shows the short programs your agent writes, with recipes you can reuse.
- [Functions](functions.md) lists every function your agent's programs can call.
- [Settings](settings.md) keeps your agent to the sites you choose, and changes the pace.
- [Security](../SECURITY.md) explains what protects you from pages that try to instruct your agent.
