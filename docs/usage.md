# Working with your agent

[← Docs](README.md)

Ask your agent for what you need in plain words, and it uses browserfriend's browser to do it.

- [Asking your agent](#asking-your-agent)
- [Signing in](#signing-in)
- [When it needs you](#when-it-needs-you)
- [Speed](#speed)
- [What happens behind the scenes](#what-happens-behind-the-scenes)

## Asking your agent

Ask for the result you want, in plain words. Your agent opens the pages, clicks, types and reads in browserfriend's window, and brings back only the answer.

> Open news.ycombinator.com and list the top 5 stories with their links.

> Find the cheapest flight from Lisbon to Berlin on 12 March on airline.example.

> Sign up on app.example with my work email, then tell me what the welcome email asks me to do.

The way you ask changes what comes back, and how many tokens it costs.

| Instead of | Ask | Why |
|---|---|---|
| "Look at the laptops on shop.example" | "List the name and price of each laptop under $1000 on shop.example" | Your agent returns just that, not the whole page |
| "Find me a cheap flight" | "Find the cheapest flight on airline.example" | Naming the site saves a search |
| "Get the orders" | "Get my orders from last month as a CSV table" | A format you can paste straight into a sheet |
| "Check the site" | "Use browserfriend to check the site" | If your app has more than one browser tool, this picks browserfriend |

## Signing in

browserfriend's browser has its own profile, apart from your everyday browser, and keeps its sign-ins between sessions. Sign in to a site once, and your agent stays signed in there.

There are three ways to sign in.

**Let your agent open the site.** When it reaches a sign-in page, it asks you to sign in in browserfriend's window.

**Sign in before you ask.** Open the browser yourself on the site's sign-in page. The window stays open after your agent's session ends.

```sh
npx browserfriend start https://site.example/login
```

**Save the sign-in.** For a site that signs you out often, save the username and password, and your agent signs in by itself without ever seeing the password.

```sh
npx browserfriend password add bank.com
```

It asks for the username and password and keeps them in your computer's keychain, the macOS Keychain, the Windows Credential Manager or the keyring on Linux. To pipe them in from your password manager, give the username and the password a line each on standard input.

A saved password is safe from look-alike sites. browserfriend types it only into a password field on that site's own pages, and cuts it from anything your agent reads back.

| To | Run |
|---|---|
| See the sites you saved | `npx browserfriend password list` |
| Remove one | `npx browserfriend password remove bank.com` |

If you installed with Go, drop `npx` from these commands. To keep your agent from typing any password but the ones you saved, see the [`passwords`](settings.md#passwords) setting.

## When it needs you

**Captcha checkboxes.** When a captcha asks you to tick "Verify you are human" or "I'm not a robot", your agent clicks the box itself, the way you would. To solve every captcha yourself instead, set [`captchas`](settings.md#captchas) to `person`.

**Picture puzzles.** These are always left to you. Your agent is told the page shows one, and asks you to solve it in browserfriend's window. browserfriend then waits longer between page loads on that site, for the next hour.

**Dialogs.** When a page opens a dialog, browserfriend answers it so the page doesn't freeze, and tells your agent what it said. An alert is acknowledged. A confirmation, a prompt or a "leave site?" question is declined, so nothing is agreed to on your behalf.

**Handing you a tab.** With the [`session` feature](settings.md#features) on, your agent can bring a tab to the front for you, for a captcha, a sign-in or anything else it needs a person for. That tab stays open after the session ends, so you can finish in your own time.

## Speed

browserfriend clicks, scrolls and types at a person's pace, because that is what sites expect. When speed matters more, ask your agent to "set the pace to 0 for this session".

| Pace | What you get |
|---|---|
| `1`, the default | A person's pace. The safest on sites that watch how you move |
| `0.5` | Twice as fast |
| `0` | No pauses. About as fast as other browser MCP servers, but sites that watch behaviour may notice |

To change it for good, set [`timing.pace`](settings.md#pace) in your settings. The waits between page loads on one site still apply at any pace.

## What happens behind the scenes

For each step, your agent writes a short JavaScript program that calls browserfriend's functions, runs it in the browser, and keeps only what you asked for. One program can open a page, fill in a form and read the result, so your agent needs fewer turns and far fewer tokens than with one call per click.

- [Writing programs](programs.md) shows what those programs look like, if you want to follow along or write your own.
- [Running from a shell](shell.md) runs the same programs yourself, without an agent.
- [Functions](functions.md) lists every function a program can call.
- [Embedding](embedding.md#go-in-your-own-process) builds the browser into your own code, from any language or with the Go package.
