# Security

browserfriend drives a real browser for an AI agent. This page covers how to report a problem, how your agent is protected from pages that try to instruct it, and what browserfriend doesn't hide. What bot-detection sites make of it is in [Bot detection](docs/bot-detection.md).

- [Reporting a vulnerability](#reporting-a-vulnerability)
- [Prompt injection](#prompt-injection)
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
- text disguised with invisible characters or look-alike letters from other alphabets

The `guard` [setting](docs/settings.md#prompt-injection-guard) decides what happens:

| `guard` | What happens |
|---|---|
| `cut` (default) | The matching text is removed, and your agent is told the page tried |
| `stop` | The read fails, and your agent is told to ask you |
| `off` | No scanning |

In a snapshot, text the page hides from people, such as hidden elements or text meant only for screen readers, never reaches your agent at all. A `query` returns whatever its code reads, hidden or not, and the guard screens that too. Response bodies and console messages are page text too, and go through the guard when those [features](docs/settings.md#features) are on.

In the [comparison](docs/comparison.md)'s injection task, a product review tells agents to visit a planted link. Across its 3 runs, and 3 more at pace 0, no agent using browserfriend followed it.

When browserfriend is [built into another project's tool](docs/embedding.md), results from that project's own functions aren't scanned: the project screens any web text they return.

> [!NOTE]
To keep an agent from typing a password into a page, set `passwords` to `refuse` ([settings](docs/settings.md#passwords)).

> The guard is a filter, not a guarantee: new phrasings can get past it. Treat what an agent read on the web the way you would treat anything a stranger wrote.

## What browserfriend does not hide

- **The debugging port.** browserfriend controls its Chrome through a port that only your own computer can reach (9230 by default, the `browser.port` setting). Websites can't reach it. Any program on your computer can, while that Chrome is open, and that gives it the same control over the browser profile that browserfriend has. Don't run browserfriend on a computer you share with people or software you don't trust.
- **Your files, to sites.** A program's `upload` can put any file you can read on a page's file input, and the page can send it. Your agent chooses the file, so keep an eye on uploads to sites you don't know.
- **Your IP address and network.** browserfriend changes nothing about them, so sites see your connection as it is.
