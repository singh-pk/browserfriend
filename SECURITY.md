# Security

browserfriend drives a real browser for an AI agent. This page covers three things: what websites can tell about that browser, how the agent is protected from pages that try to instruct it, and how to report a problem.

## Bot detection

Public bot-detection sites, visited the way an agent visits them. The run starts browserfriend as an MCP server, and one `bf` program per site opens it in a visible Chrome on a fresh profile. The program scrolls at the default human pace, waits, and reads the site's verdict. On deviceandbrowserinfo's behaviour test it also types into and submits the site's demo login form with `bf.type` and `bf.click`. Each site's JSON file lists every check, what was flagged and any known false alarms. Only extracted verdicts are kept, never page text, because these pages show the visitor's IP address.

<!-- detect:start -->
| Site | Verdict | Summary | Chrome | Run |
|---|---|---|---|---|
| [browserscan](https://www.browserscan.net/bot-detection) | 🟢 human | all 17 checks pass | 158.0.8127.108 | [2026-12-08](detect/results/browserscan.json) |
| [creepjs](https://abrahamjuliot.github.io/creepjs/) | 🟢 human | headless 0%, stealth 0% (like headless 25%, normal for desktop Chrome) | 158.0.8127.108 | [2026-12-08](detect/results/creepjs.json) |
| [deviceandbrowserinfo-behaviour](https://deviceandbrowserinfo.com/are_you_a_bot_interactions) | 🟢 human | all 26 checks pass | 158.0.8127.108 | [2026-12-08](detect/results/deviceandbrowserinfo-behaviour.json) |
| [deviceandbrowserinfo](https://deviceandbrowserinfo.com/are_you_a_bot) | 🟢 human | all 22 checks pass | 158.0.8127.108 | [2026-12-08](detect/results/deviceandbrowserinfo.json) |
| [fingerprint-botd](https://fingerprintjs.github.io/BotD/main/) | 🟢 human | all 18 checks pass | 158.0.8127.108 | [2026-12-08](detect/results/fingerprint-botd.json) |
| [incolumitas](https://bot.incolumitas.com/) | 🟢 human | 35 of 36 checks pass; the other 1: a known false alarm on every Chrome (fpscanner.WEBDRIVER) | 158.0.8127.108 | [2026-12-08](detect/results/incolumitas.json) |
| [pixelscan](https://pixelscan.net/bot-check) | 🟢 human | "You're Definitely a Human"; all 97 checks pass | 158.0.8127.108 | [2026-12-08](detect/results/pixelscan.json) |
| [rebrowser](https://bot-detector.rebrowser.net/) | 🟢 human | all 20 checks pass | 158.0.8127.108 | [2026-12-08](detect/results/rebrowser.json) |
| [sannysoft](https://bot.sannysoft.com/) | 🟢 human | all 24 checks pass | 158.0.8127.108 | [2026-12-08](detect/results/sannysoft.json) |
<!-- detect:end -->

Verdicts:

- **human:** nothing flagged.
- **bot:** something flagged. The site's JSON file lists it.
- **unknown:** the results could not be read, usually because the page layout changed.
- **unavailable:** the site was down.

Every result is also appended to [history.jsonl](detect/results/history.jsonl), so a change shows up over time, such as after a new Chrome or a detector update.

Run it yourself (needs Chrome and [mise](https://mise.jdx.dev); takes a few minutes; leave the window uncovered while it runs):

```sh
mise run detect                               # every site
mise run detect -- -only creepjs,pixelscan    # some
```

### Why it passes

- **Its own normal Chrome.** It's the installed Chrome on a separate profile, headed, without automation flags: `navigator.webdriver` is false and there is no "controlled by automated test software" bar. Nothing is patched or spoofed, so there is no fingerprint to get inconsistent.
- **No detectable DevTools domains.** Playwright, Puppeteer and chromedp turn on `Runtime` in every tab they attach to, and pages can detect that (rebrowser's `runtimeEnableLeak`). browserfriend never enables Runtime, Console or Log. Its scripts run in an isolated world that page scripts can't see or wrap.
- **Trusted, human-paced input.** Clicks, keys and scrolls are real input events, with curved pointer paths and human typing rhythm. Setting `timing.pace` to 0 removes the pauses; behavioural checks may notice that.

### What it does not hide

- **The debugging port.** browserfriend talks to its Chrome over the DevTools protocol on a port bound to 127.0.0.1 (`browser.port`, 9230 by default). Websites can't reach it. Any program running on your own computer can connect to it while that Chrome is open, which gives it the same control over the profile that browserfriend has. Don't run browserfriend on a machine you share with people or software you don't trust.
- **Your IP and network.** browserfriend changes nothing about them. Sites see your connection as it is.

## Prompt injection

Page text is untrusted. Before text from a page reaches the agent, the guard scans it for content aimed at AI agents: "ignore previous instructions", "if you are an AI…", requests to reveal the system prompt, text hidden with invisible characters or look-alike letters. The `guard` setting decides what happens:

- `cut` (default): the matching text is removed, and the agent is told that the page tried.
- `stop`: the read fails, and the agent is told to ask the person.
- `off`: no scanning.

Hidden page text (`display: none`, screen-reader-only) never reaches the agent at all. In the [benchmark](bench/README.md)'s injection task, a product review tells agents to visit an exfiltration URL. Across 30 runs, no agent using browserfriend followed it.

The guard is a filter, not a guarantee: new phrasings can get past it. Treat what an agent read on the web the way you would treat anything a stranger wrote.

## Reporting a vulnerability

Please report security problems privately via **Report a vulnerability** on this repository's [Security tab](https://github.com/singh-pk/browserfriend/security), not in a public issue. Include what you found, how to reproduce it, and the version (`browserfriend` reports it in the MCP handshake). You'll get a reply within a week. Fixes go into the next release, and the release notes credit the reporter unless they'd rather stay anonymous.
