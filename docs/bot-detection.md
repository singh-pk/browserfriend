# Bot detection

[← Docs](README.md)

browserfriend is checked against 9 public bot-detection sites and against real sites behind bot protection. Here's what they say, and why it passes.

- [Public test sites](#public-test-sites)
- [Real sites](#real-sites)
- [How the real sites are tested](#how-the-real-sites-are-tested)
- [Why it passes](#why-it-passes)
- [Check it yourself](#check-it-yourself)

## Public test sites

These are the sites people use to test their own browsers. Each one is visited the way your agent would visit it, in a normal visible Chrome on a fresh profile at the default human pace, and then its verdict is read.

<!-- detect:start -->
| Site | Result | Details |
|---|---|---|
| [browserscan](https://www.browserscan.net/bot-detection) | [🟢 human](../detect/results/browserscan.json) | all 17 checks pass |
| [creepjs](https://abrahamjuliot.github.io/creepjs/) | [🟢 human](../detect/results/creepjs.json) | headless 0%, stealth 0% (like headless 25%, normal for desktop Chrome) |
| [deviceandbrowserinfo-behaviour](https://deviceandbrowserinfo.com/are_you_a_bot_interactions) | [🟢 human](../detect/results/deviceandbrowserinfo-behaviour.json) | all 26 checks pass |
| [deviceandbrowserinfo](https://deviceandbrowserinfo.com/are_you_a_bot) | [🟢 human](../detect/results/deviceandbrowserinfo.json) | all 22 checks pass |
| [fingerprint-botd](https://fingerprintjs.github.io/BotD/main/) | [🟢 human](../detect/results/fingerprint-botd.json) | all 18 checks pass |
| [incolumitas](https://bot.incolumitas.com/) | [🟢 human](../detect/results/incolumitas.json) | 35 of 36 checks pass. Known false alarm on every Chrome: fpscanner.WEBDRIVER |
| [pixelscan](https://pixelscan.net/bot-check) | [🟢 human](../detect/results/pixelscan.json) | "You're Definitely a Human", all 97 checks pass |
| [rebrowser](https://bot-detector.rebrowser.net/) | [🟢 human](../detect/results/rebrowser.json) | all 20 checks pass |
| [sannysoft](https://bot.sannysoft.com/) | [🟢 human](../detect/results/sannysoft.json) | all 24 checks pass |

Last run on 2026-12-24 with Chrome 159. Each result links to its file.
<!-- detect:end -->

Every optional [feature](settings.md#features) is turned on for these runs, to show that none of them gives browserfriend away. On deviceandbrowserinfo's behaviour test, it also types into the site's demo sign-in form and submits it.

| Result | Meaning |
|---|---|
| 🟢 human | Nothing flagged |
| 🔴 bot | Something flagged |
| ⚪ unknown | The site's verdict couldn't be read, usually because its page changed |
| ⚪ unavailable | The site was down |

Each result file lists every check the site ran, anything it flagged, and its known false alarms. Only the verdicts are kept, never the pages, because these sites show the visitor's IP address. Every run is kept, so a change shows up over time, such as after a Chrome update.

## Real sites

Test pages say what a browser shows. Real sites decide whether to let it in, and they weigh the network as much as the browser. So browserfriend is also run against pages that each show one kind of bot check, such as a Cloudflare challenge, Turnstile or reCAPTCHA v3's score, against real sites behind bot protection, and against [Stealth Bench V2](https://github.com/browser-use/browser-infra-stealth-bench)'s 100 hard sites.

<!-- access:start -->
| Test | browserfriend | Plain Chrome |
|---|---|---|
| [Challenges and real sites × 2, clicking a checkbox](../detect/results/access/challenges-agent.json) | **24 of 26 (92.3%)** | Not run |
| [Challenges and real sites × 2, only looking](../detect/results/access/challenges.json) | 22 of 26 (84.6%) | 16 of 26 (61.5%) |
| [Stealth Bench V2, 100 hard sites × 2, clicking a checkbox](../detect/results/access/stealthbench-agent.json) | **177 of 200 (88.5%)** | Not run |
| [Stealth Bench V2, 100 hard sites × 2, only looking](../detect/results/access/stealthbench.json) | 164 of 200 (82.0%) | 52 of 200 (26.0%) |

The runs were made on 2026-12-19 from a home network with Chrome 159. Each test links to its results.

Only looking at the challenges and real sites, browserfriend got through on 100.0% of the attempts a plain Chrome got through on, and it alone got through on 6. A plain Chrome alone got through on 0.

Only looking at Stealth Bench's sites, browserfriend got through on 100.0% of the attempts a plain Chrome got through on, and it alone got through on 112. A plain Chrome alone got through on 0.

Stealth Bench's pages were judged by claude-opus-5-5 with the benchmark's own prompt, so these numbers aren't directly comparable with its published scores.

### Site by site

Each challenge and real site, with 2 attempts each. Clicking means clicking a checkbox, looking means only looking, and protection is what the page showed.

| Site | What it tests | Clicking | Looking | Plain Chrome | Protection |
|---|---|---|---|---|---|
| [cloudflare-challenge](https://www.scrapingcourse.com/cloudflare-challenge) | Cloudflare managed challenge | 🟢 2 of 2 | 🟢 2 of 2 | 🔴 0 of 2 | cloudflare, turnstile |
| [cloudflare-antibot](https://www.scrapingcourse.com/antibot-challenge) | Cloudflare antibot challenge | 🟢 2 of 2 | 🟢 2 of 2 | 🔴 0 of 2 | cloudflare, turnstile |
| [nowsecure](https://nowsecure.nl/) | Cloudflare challenge (nodriver's test page) | 🟢 2 of 2 | 🟢 2 of 2 | 🟢 2 of 2 | cloudflare, turnstile |
| [turnstile-non-interactive](https://peet.ws/turnstile-test/non-interactive.html) | Turnstile, no click | 🟢 2 of 2 | 🟢 2 of 2 | 🟢 2 of 2 | cloudflare, recaptcha, turnstile |
| [turnstile-invisible](https://peet.ws/turnstile-test/invisible.html) | Turnstile, invisible | 🟢 2 of 2 | 🟢 2 of 2 | 🟢 2 of 2 | cloudflare, recaptcha, turnstile |
| [turnstile-managed](https://peet.ws/turnstile-test/managed.html) | Turnstile, managed (may ask for a click) | 🟢 2 of 2 | 🔴 0 of 2 | 🔴 0 of 2 | cloudflare, recaptcha, turnstile |
| [recaptcha-v3](https://recaptcha-demo.appspot.com/recaptcha-v3-request-scores.php) | reCAPTCHA v3 score (0.7 or more passes) | 🟢 2 of 2 | 🟢 2 of 2 | 🟢 2 of 2 | recaptcha |
| [leboncoin](https://www.leboncoin.fr/) | real site | 🔴 0 of 2 | 🔴 0 of 2 | 🔴 0 of 2 | datadome |
| [zillow](https://www.zillow.com/) | real site | 🟢 2 of 2 | 🟢 2 of 2 | 🟢 2 of 2 | perimeterx |
| [footlocker](https://www.footlocker.com/) | real site | 🟢 2 of 2 | 🟢 2 of 2 | 🟢 2 of 2 | queue-it |
| [nike](https://www.nike.com/) | real site | 🟢 2 of 2 | 🟢 2 of 2 | 🟢 2 of 2 | akamai |
| [ticketmaster](https://www.ticketmaster.com/) | real site | 🟢 2 of 2 | 🟢 2 of 2 | 🟢 2 of 2 | recaptcha, kasada |
| [hyatt](https://www.hyatt.com/) | real site | 🟢 2 of 2 | 🟢 2 of 2 | ⚪ 0 of 2 | cloudflare |
<!-- access:end -->

## How the real sites are tested

- **Each attempt** is a fresh profile in a visible Chrome at the default pace. The page is observed 20 and 60 seconds after it starts loading, as Stealth Bench does, with one glance down the page and back in between.
- **Judging.** A check page scores itself. Every other page is judged by Claude from its text and screenshots, with Stealth Bench's own judging prompt.
- **Only looking** is Stealth Bench's own way of testing. **Clicking a checkbox** also clicks a captcha's checkbox when one shows, as your agent does by default.
- **Plain Chrome** is a plain Chrome opened at the same moment on the same network, with nothing attached while it loads, only looking. It's what any browser on that network gets before anyone clicks anything.
- **Protection seen** is what the page itself showed, such as the scripts and cookies of Cloudflare, DataDome, HUMAN or Akamai, not what the site is said to use.
- **The network.** Runs are made on demand from a computer on a named network, never from a datacenter, and each result says which. Stealth Bench's published scores used an OpenAI model as judge and ran their plain browsers from a datacenter.

## Why it passes

| Reason | How |
|---|---|
| **A normal Chrome** | Your installed Chrome, in a visible window, on its own profile. It doesn't announce itself as automated, and there's no "controlled by automated test software" bar. Nothing is faked, so its fingerprint is consistent. |
| **Nothing for pages to detect** | Automation libraries such as Playwright and Puppeteer switch on a Chrome debugging feature that pages can detect. browserfriend never does, and its own scripts run where the page's scripts can't see them. |
| **Human input** | Real mouse and keyboard input, with curved mouse paths and a person's typing rhythm. Setting the pace to 0 removes the pauses, and sites that watch behaviour may notice. |

[How it works](how-it-works.md#leaving-few-traces-in-the-page) has more. Detection is an arms race, so no tool can promise never to be flagged, and browserfriend doesn't hide your IP address or network.

## Check it yourself

The test runners are open source, in the repository's [detect](../detect/) folder, with every past result. Anyone can run them with their own Chrome, from a clone of the repository.

```sh
go run ./detect                                    # the public test sites
go run ./detect/access -network home               # the challenges and real sites
go run ./detect/access -network home -set stealthbench -reps 2   # Stealth Bench V2
```
