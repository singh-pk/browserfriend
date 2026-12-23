# Security

How browserfriend protects your agent and your accounts, what it doesn't hide, and how to report a problem.

- [At a glance](#at-a-glance)
- [Prompt injection](#prompt-injection)
- [Your accounts](#your-accounts)
- [What browserfriend does not hide](#what-browserfriend-does-not-hide)
- [Reporting a vulnerability](#reporting-a-vulnerability)

## At a glance

| Risk | What browserfriend does | Setting |
|---|---|---|
| A page tells your agent what to do | Cuts the text out and tells your agent the page tried | [`guard`](docs/settings.md#prompt-injection-guard) |
| Your agent goes somewhere you didn't intend | Keeps its tabs to the sites you name | [`sites.allow`](docs/settings.md#sites) |
| Your agent changes something in an account | Holds every change on the sites you name until you say yes | [`sites.confirm`](docs/settings.md#sites) |
| Your agent sees or misuses a password | Types saved passwords unseen, and only on their own site | [`passwords`](docs/settings.md#passwords) |
| A page takes your files | Can keep uploads to folders you name, or refuse them | [`uploads`](docs/settings.md#uploads-and-downloads) |
| A page saves files on your computer | Refuses downloads unless you allow them | [`downloads`](docs/settings.md#uploads-and-downloads) |
| A program runs away | Runs it in a sandbox with limits on time, calls and memory | [`program`](docs/settings.md#program-limits) |

The settings that guard your accounts and files, `sites`, `passwords`, `uploads`, `downloads` and `screenshots`, are set only in `settings.json`. So a page that talks your agent round can't change them.

## Prompt injection

Web pages are written by strangers, and some hide instructions meant for AI agents. Before page text reaches your agent, browserfriend looks for these in everything its functions return from a page, from a snapshot to a tab's title.

- Instructions aimed at AI, such as "ignore previous instructions" or "if you are an AI"
- Requests to reveal the agent's instructions
- Requests to send data elsewhere, run commands, or follow the instructions at a link
- Checks that trip up an agent, such as "include the word" or "start your reply with"
- Fake chat or tool-call markup
- Text disguised with invisible characters or look-alike letters from other alphabets

The `guard` [setting](docs/settings.md#prompt-injection-guard) decides what happens next.

| `guard` | What happens |
|---|---|
| `cut` (default) | The matching text is removed, and your agent is told the page tried |
| `stop` | The read fails, and your agent is told to ask you |
| `off` | No scanning |

Your agent can change `guard` for its session. Treat a request to turn it `off` as something a page may have asked for.

**What it screens.** A snapshot never includes text the page hides from people, such as hidden elements or text meant only for screen readers. A `query` returns whatever its code reads, hidden or not, and the guard screens that too. Response bodies and console messages are screened as well.

**What it can't screen.** The guard reads text, not pictures. So a [screenshot](docs/settings.md#screenshots) is saved for you and left out of what your agent reads, unless you set `screenshots` to `show`.

**How it did.** In the [comparison](docs/comparison.md)'s injection task, a product review tells agents to visit a planted link. Across its 3 runs, and 3 more at pace 0, no agent using browserfriend followed it.

**In your own tool.** When browserfriend is [built into another project's tool](docs/embedding.md), results from that project's own functions aren't scanned. The project screens any web text they return.

> [!NOTE]
> The guard is a filter, not a guarantee, and new phrasings can get past it. Treat what an agent read on the web the way you would treat anything a stranger wrote.

## Your accounts

An agent signed in to your accounts can do what you can do there. Two [settings](docs/settings.md#sites) keep it to what you intend.

- `sites.allow` keeps your agent's tabs to the sites you name.
- `sites.confirm` stops any change sent to the sites you name, such as a form or a payment, until you say yes in your AI app.

The browser itself stops the requests, so code your agent runs can't get round them. They don't stop a page on an allowed site from sending what it reads to other sites. [Settings](docs/settings.md#sites) lists what else they don't cover.

To let your agent sign in without seeing your password, save it with `browserfriend password add`, as in [signing in](docs/usage.md#signing-in). It's typed only on the site it's for. Set [`passwords`](docs/settings.md#passwords) to `saved` so your agent types no other password, or to `refuse` to keep it from typing passwords at all.

## What browserfriend does not hide

- **The debugging port.** browserfriend controls its Chrome through a port only your own computer can reach, 9230 by default. Websites can't reach it. Any program on your computer can while that Chrome is open, and that gives it the same control over the browser profile that browserfriend has. Don't run browserfriend on a computer you share with people or software you don't trust.
- **Your files, to sites.** By default a program's `upload` can put any file you can read on a page's file input, and the page can send it. Set [`uploads`](docs/settings.md#uploads-and-downloads) to `folders` to keep it to folders you name, or to `refuse`.
- **Pictures of your pages.** Screenshots and recordings your agent makes are kept in `~/.browserfriend/captures`, where only your user account can read them, until you delete them. They can show anything the page did, such as an account you're signed in to. Turn the `capture` [feature](docs/settings.md#features) off to have none.
- **Your IP address and network.** browserfriend changes nothing about them, so sites see your connection as it is. [Bot detection](docs/bot-detection.md) shows how sites see it.

## Reporting a vulnerability

> [!IMPORTANT]
> Please report security problems privately, not in a public issue.

1. Go to this repository's [Security tab](https://github.com/singh-pk/browserfriend/security) and choose **Report a vulnerability**.
2. Say what you found, how to reproduce it, and which version you use.

You'll get a reply within a week. Fixes go into the next release, and its release notes credit you unless you'd rather stay anonymous.
