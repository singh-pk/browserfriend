# Security

browserfriend drives a real browser for an AI agent. This page covers how to report a problem, how your agent is protected from pages that try to instruct it, and what browserfriend doesn't hide. What bot-detection sites make of it is in [Bot detection](docs/bot-detection.md).

- [Reporting a vulnerability](#reporting-a-vulnerability)
- [Prompt injection](#prompt-injection)
- [Your accounts](#your-accounts)
- [What browserfriend does not hide](#what-browserfriend-does-not-hide)

## Reporting a vulnerability

> [!IMPORTANT]
> Please report security problems privately, not in a public issue.

1. Go to this repository's [Security tab](https://github.com/singh-pk/browserfriend/security) and choose **Report a vulnerability**.
2. Say what you found, how to reproduce it, and which version you use.

You'll get a reply within a week. Fixes go into the next release, and its release notes credit you unless you'd rather stay anonymous.

## Prompt injection

Web pages are written by strangers, and some hide instructions meant for AI agents. Before page text reaches your agent, browserfriend looks for these, in everything its functions return from a page, from a snapshot to a tab's title:

- instructions aimed at AI ("ignore previous instructions", "if you are an AI…")
- requests to reveal the agent's instructions
- requests to send data elsewhere, run commands, or follow the instructions at a link
- checks that trip up an agent, such as "include the word…" or "start your reply with…"
- fake chat or tool-call markup
- text disguised with invisible characters or look-alike letters from other alphabets

The `guard` [setting](docs/settings.md#prompt-injection-guard) decides what happens:

| `guard` | What happens |
|---|---|
| `cut` (default) | The matching text is removed, and your agent is told the page tried |
| `stop` | The read fails, and your agent is told to ask you |
| `off` | No scanning |

Your agent can change `guard` for its session, unlike `passwords`, `captchas`, `sites`, `uploads` and `downloads`, which only `settings.json` sets. Treat a request to turn it `off` as something a page may have asked for.

In a snapshot, text the page hides from people, such as hidden elements or text meant only for screen readers, never reaches your agent at all. A `query` returns whatever its code reads, hidden or not, and the guard screens that too. Response bodies and console messages are page text too, and go through the guard when those [features](docs/settings.md#features) are on.

In the [comparison](docs/comparison.md)'s injection task, a product review tells agents to visit a planted link. Across its 3 runs, and 3 more at pace 0, no agent using browserfriend followed it.

When browserfriend is [built into another project's tool](docs/embedding.md), results from that project's own functions aren't scanned: the project screens any web text they return.

> [!NOTE]
> The guard is a filter, not a guarantee: new phrasings can get past it. Treat what an agent read on the web the way you would treat anything a stranger wrote.

## Your accounts

An agent signed in to your accounts can do what you can do there. Two [settings](docs/settings.md#sites) keep it to what you intend:

- `sites.allow` keeps your agent's tabs to the sites you name.
- `sites.confirm` stops any change sent to the sites you name, such as a form or a payment, until you say yes in your AI app.

The browser itself stops the requests, so code the agent runs can't get round them, and a page can't talk the agent into changing them: they're set only in `settings.json`. They don't stop a page on an allowed site from sending what it reads to other sites. The settings page lists what else they don't cover.

To let an agent sign in without seeing your password, save it with `browserfriend password add` ([sign-ins](docs/usage.md#signing-in)). It's typed only on the site it's for. Set `passwords` to `saved` so the agent types no other password, or to `refuse` to keep it from typing passwords at all ([settings](docs/settings.md#passwords)).

## What browserfriend does not hide

- **The debugging port.** browserfriend controls its Chrome through a port that only your own computer can reach (9230 by default, the `browser.port` setting). Websites can't reach it. Any program on your computer can, while that Chrome is open, and that gives it the same control over the browser profile that browserfriend has. Don't run browserfriend on a computer you share with people or software you don't trust.
- **Your files, to sites.** By default a program's `upload` can put any file you can read on a page's file input, and the page can send it. Set `uploads` to `folders` to keep it to folders you name, or to `refuse` ([settings](docs/settings.md#uploads-and-downloads)). Downloads are refused unless you allow them.
- **Your IP address and network.** browserfriend changes nothing about them, so sites see your connection as it is.
