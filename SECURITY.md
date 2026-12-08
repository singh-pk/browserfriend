# Security

browserfriend drives a real browser for an AI agent. This page covers how to report a problem, how the agent is protected from pages that try to instruct it, and what browserfriend doesn't hide. What bot-detection sites make of it is in [Bot detection](docs/bot-detection.md).

- [Reporting a vulnerability](#reporting-a-vulnerability)
- [Prompt injection](#prompt-injection)
- [What browserfriend does not hide](#what-browserfriend-does-not-hide)

## Reporting a vulnerability

> [!IMPORTANT]
> Please report security problems privately, not in a public issue.

1. Go to this repository's [Security tab](https://github.com/singh-pk/browserfriend/security) and choose **Report a vulnerability**.
2. Say what you found, how to reproduce it, and which version you use. browserfriend reports its version in the MCP handshake.

You'll get a reply within a week. Fixes go into the next release, and its release notes credit you unless you'd rather stay anonymous.

## Prompt injection

Page text is untrusted. Before it reaches the agent, the guard scans it for content aimed at AI agents: "ignore previous instructions", "if you are an AI…", requests to reveal the system prompt, and text disguised with invisible characters or look-alike letters. The `guard` setting decides what happens:

| `guard` | What happens |
|---|---|
| `cut` (default) | The matching text is removed, and the agent is told the page tried |
| `stop` | The read fails, and the agent is told to ask you |
| `off` | No scanning |

Response bodies and console messages are page text too, and go through the guard when those [features](docs/settings.md#features) are on. Hidden page text, such as `display: none` or text only screen readers get, never reaches the agent. When browserfriend is [embedded](docs/embedding.md) in a project's tool, the project's own tools' results aren't scanned: the project screens any web text they return. In the [benchmark](bench/README.md)'s injection task, a product review tells agents to visit an exfiltration URL. Across 30 runs, no agent using browserfriend followed it.

> [!NOTE]
> The guard is a filter, not a guarantee: new phrasings can get past it. Treat what an agent read on the web the way you would treat anything a stranger wrote.

## What browserfriend does not hide

- **The debugging port.** browserfriend controls its Chrome over the DevTools protocol on a port bound to 127.0.0.1 (`browser.port`, 9230 by default). Websites can't reach it. Any program on your own computer can, while that Chrome is open, which gives it the same control over the profile that browserfriend has. Don't run browserfriend on a computer you share with people or software you don't trust.
- **Your IP address and network.** browserfriend changes nothing about them, so sites see your connection as it is.
