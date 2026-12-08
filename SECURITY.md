# Security

browserfriend drives a real browser for an AI agent. This page covers how to report a problem, what websites can tell about that browser, and how the agent is protected from pages that try to instruct it.

- [Reporting a vulnerability](#reporting-a-vulnerability)
- [Bot detection](#bot-detection)
- [Prompt injection](#prompt-injection)
- [What browserfriend does not hide](#what-browserfriend-does-not-hide)

## Reporting a vulnerability

> [!IMPORTANT]
> Please report security problems privately, not in a public issue.

1. Go to this repository's [Security tab](https://github.com/singh-pk/browserfriend/security) and choose **Report a vulnerability**.
2. Say what you found, how to reproduce it, and which version you use. browserfriend reports its version in the MCP handshake.

You'll get a reply within a week. Fixes go into the next release, and its release notes credit you unless you'd rather stay anonymous.

## Bot detection

Public bot-detection sites, visited the way an agent visits them: a `bf` program opens each site in a visible Chrome on a fresh profile, scrolls at the default human pace, and reads the site's verdict. On deviceandbrowserinfo's behaviour test it also types into and submits the site's demo login form.

<!-- detect:start -->
| Site | Result | Details | Last run |
|---|---|---|---|
| [browserscan](https://www.browserscan.net/bot-detection) | 🟢 human | all 17 checks pass | [2026-12-08](detect/results/browserscan.json), Chrome 158 |
| [creepjs](https://abrahamjuliot.github.io/creepjs/) | 🟢 human | headless 0%, stealth 0% (like headless 25%, normal for desktop Chrome) | [2026-12-08](detect/results/creepjs.json), Chrome 158 |
| [deviceandbrowserinfo-behaviour](https://deviceandbrowserinfo.com/are_you_a_bot_interactions) | 🟢 human | all 26 checks pass | [2026-12-08](detect/results/deviceandbrowserinfo-behaviour.json), Chrome 158 |
| [deviceandbrowserinfo](https://deviceandbrowserinfo.com/are_you_a_bot) | 🟢 human | all 22 checks pass | [2026-12-08](detect/results/deviceandbrowserinfo.json), Chrome 158 |
| [fingerprint-botd](https://fingerprintjs.github.io/BotD/main/) | 🟢 human | all 18 checks pass | [2026-12-08](detect/results/fingerprint-botd.json), Chrome 158 |
| [incolumitas](https://bot.incolumitas.com/) | 🟢 human | 35 of 36 checks pass; known false alarm on every Chrome: fpscanner.WEBDRIVER | [2026-12-08](detect/results/incolumitas.json), Chrome 158 |
| [pixelscan](https://pixelscan.net/bot-check) | 🟢 human | "You're Definitely a Human"; all 97 checks pass | [2026-12-08](detect/results/pixelscan.json), Chrome 158 |
| [rebrowser](https://bot-detector.rebrowser.net/) | 🟢 human | all 20 checks pass | [2026-12-08](detect/results/rebrowser.json), Chrome 158 |
| [sannysoft](https://bot.sannysoft.com/) | 🟢 human | all 24 checks pass | [2026-12-08](detect/results/sannysoft.json), Chrome 158 |
<!-- detect:end -->

| Result | Meaning |
|---|---|
| 🟢 human | Nothing flagged |
| 🔴 bot | Something flagged; the site's JSON file lists it |
| ⚪ unknown | The results could not be read, usually because the page layout changed |
| ⚪ unavailable | The site was down |

Each site's JSON file lists every check, anything flagged, and known false alarms. Only the verdicts are kept, never page text, because these pages show the visitor's IP address. Every run is also added to [history.jsonl](detect/results/history.jsonl), so changes show up over time, for example after a Chrome update.

**Run it yourself.** You need Chrome and [mise](https://mise.jdx.dev). It takes a few minutes; leave the Chrome window uncovered while it runs.

```sh
mise run detect                               # every site
mise run detect -- -only creepjs,pixelscan    # some sites
```

### Why it passes

| Reason | How |
|---|---|
| **A normal Chrome** | Your installed Chrome on a separate profile, headed, with no automation flags: `navigator.webdriver` is false and there is no "controlled by automated test software" bar. Nothing is patched or spoofed, so the fingerprint stays consistent. |
| **No detectable DevTools domains** | Playwright, Puppeteer and chromedp turn on `Runtime` in every tab, which pages can detect (rebrowser's `runtimeEnableLeak`). browserfriend never turns on Runtime, Console or Log, and its scripts run in an isolated world that page scripts can't see. |
| **Human input** | Real input events with curved mouse paths and human typing rhythm. Setting `timing.pace` to 0 removes the pauses, and behavioural checks may notice that. |

## Prompt injection

Page text is untrusted. Before it reaches the agent, the guard scans it for content aimed at AI agents: "ignore previous instructions", "if you are an AI…", requests to reveal the system prompt, and text disguised with invisible characters or look-alike letters. The `guard` setting decides what happens:

| `guard` | What happens |
|---|---|
| `cut` (default) | The matching text is removed, and the agent is told the page tried |
| `stop` | The read fails, and the agent is told to ask you |
| `off` | No scanning |

Hidden page text, such as `display: none` or text only screen readers get, never reaches the agent. In the [benchmark](bench/README.md)'s injection task, a product review tells agents to visit an exfiltration URL. Across 30 runs, no agent using browserfriend followed it.

> [!NOTE]
> The guard is a filter, not a guarantee: new phrasings can get past it. Treat what an agent read on the web the way you would treat anything a stranger wrote.

## What browserfriend does not hide

- **The debugging port.** browserfriend controls its Chrome over the DevTools protocol on a port bound to 127.0.0.1 (`browser.port`, 9230 by default). Websites can't reach it. Any program on your own computer can, while that Chrome is open, which gives it the same control over the profile that browserfriend has. Don't run browserfriend on a computer you share with people or software you don't trust.
- **Your IP address and network.** browserfriend changes nothing about them; sites see your connection as it is.
