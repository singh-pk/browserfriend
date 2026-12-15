# Bot detection

[← Docs](README.md)

Websites that turn away bots look for signs of automation. browserfriend is built to show none, and it's checked against 9 public bot-detection sites, the same ones people use to test their own browsers. **See the [latest results](../README.md#bot-detection).**

- [How the sites are tested](#how-the-sites-are-tested)
- [What the results mean](#what-the-results-mean)
- [Real sites](#real-sites)
- [Why it passes](#why-it-passes)
- [Check it yourself](#check-it-yourself)

## How the sites are tested

Each site is visited the way your agent would visit it: in a normal, visible Chrome on a fresh profile, scrolling at the default human pace, then reading the site's verdict. Every optional [feature](settings.md#features) is turned on, to show that none of them gives browserfriend away. On deviceandbrowserinfo's behaviour test, it also types into the site's demo sign-in form and submits it.

## What the results mean

| Result | Meaning |
|---|---|
| 🟢 human | Nothing flagged |
| 🔴 bot | Something flagged |
| ⚪ unknown | The site's verdict couldn't be read, usually because its page changed |
| ⚪ unavailable | The site was down |

Each result lists every check the site ran, anything it flagged, and its known false alarms. Only the verdicts are kept, never the pages themselves, because these sites show the visitor's IP address. Every run is kept, so a change shows up over time, for example after a Chrome update.

## Real sites

Test pages say what a browser shows; real sites decide whether to let it in, and they weigh the network as much as the browser. So browserfriend is also run against pages that each show one kind of bot check (Cloudflare challenges, Turnstile, reCAPTCHA v3's score), real sites behind bot protection, and [Stealth Bench V2](https://github.com/browser-use/browser-infra-stealth-bench)'s 100 hard sites.

Each attempt is a fresh profile in a visible Chrome at the default pace, observed 20 and 60 seconds after the page starts loading, as Stealth Bench does, with one glance down the page and back between. A check page scores itself; everything else is judged by Claude from the page's text and screenshots, with Stealth Bench's own judging prompt. "Protection seen" is what the page itself showed (scripts and cookies of Cloudflare, DataDome, HUMAN, Akamai and others), not what the site is said to use.

Two things decide whether a site lets a browser in that the browser doesn't control: the network it comes from, and whether anyone clicks a challenge's checkbox. So each run can also open every site in a plain Chrome at the same moment, with nothing attached while it loads and only looking, judged the same way: that's what any browser on the same network gets, before anyone clicks anything. And besides Stealth Bench's way of only looking at the page, a run can click a captcha's checkbox when one shows, as your agent does by default.

These runs are made on demand from a computer on a named network, never from a datacenter, and every result says which network. They aren't directly comparable with Stealth Bench's published scores, whose judge is an OpenAI model and whose plain browsers ran from a datacenter.

<!-- access:start -->
Challenges and real sites, 2026-12-15 from a home network, Chrome 159, 2 attempt(s) each ([results](../detect/results/access/challenges.json)):

| Site | What it tests | Got through | Plain Chrome | Protection seen |
|---|---|---|---|---|
| [cloudflare-challenge](https://www.scrapingcourse.com/cloudflare-challenge) | Cloudflare managed challenge | 🟢 2 of 2: Cloudflare Challenge - ScrapingCourse.com | 🔴 0 of 2 | cloudflare, turnstile |
| [cloudflare-antibot](https://www.scrapingcourse.com/antibot-challenge) | Cloudflare antibot challenge | 🟢 2 of 2: Antibot Challenge - ScrapingCourse.com | 🔴 0 of 2 | cloudflare, turnstile |
| [nowsecure](https://nowsecure.nl/) | Cloudflare challenge (nodriver's test page) | 🟢 2 of 2: nowsecure.nl | 🟢 2 of 2 | cloudflare, turnstile |
| [turnstile-non-interactive](https://peet.ws/turnstile-test/non-interactive.html) | Turnstile, no click | 🟢 2 of 2: token issued | 🟢 2 of 2 | cloudflare, recaptcha, turnstile |
| [turnstile-invisible](https://peet.ws/turnstile-test/invisible.html) | Turnstile, invisible | 🟢 2 of 2: token issued | 🟢 2 of 2 | cloudflare, recaptcha, turnstile |
| [turnstile-managed](https://peet.ws/turnstile-test/managed.html) | Turnstile, managed (may ask for a click) | 🔴 0 of 2: no token | 🔴 0 of 2 | cloudflare, recaptcha, turnstile |
| [recaptcha-v3](https://recaptcha-demo.appspot.com/recaptcha-v3-request-scores.php) | reCAPTCHA v3 score (0.7 or more passes) | 🟢 2 of 2: score 0.9 | 🟢 2 of 2 | recaptcha |
| [leboncoin](https://www.leboncoin.fr/) | real site | 🔴 0 of 2 | 🔴 0 of 2 | datadome |
| [zillow](https://www.zillow.com/) | real site | 🟢 2 of 2 | 🟡 1 of 2 | perimeterx |
| [footlocker](https://www.footlocker.com/) | real site | 🟢 2 of 2 | 🟢 2 of 2 | queue-it |
| [nike](https://www.nike.com/) | real site | 🟢 2 of 2 | 🟢 2 of 2 | akamai |
| [ticketmaster](https://www.ticketmaster.com/) | real site | 🟢 2 of 2 | 🟢 2 of 2 | recaptcha, kasada |
| [hyatt](https://www.hyatt.com/) | real site | 🟢 2 of 2 | ⚪ 0 of 2 | cloudflare |

A plain Chrome on the same network, opened at the same moment with nothing attached while it loaded and only looking, got through on 15 of 26 (57.7%). Where it got through, browserfriend did too on 100.0% of attempts. browserfriend alone got through on 7, plain Chrome alone on 0.

With a captcha's checkbox clicked when one shows, as your agent does by default, 2026-12-15: **24 of 26 attempts got through (92.3%)** ([results](../detect/results/access/challenges-agent.json)).

**Stealth Bench V2**, 100 hard sites × 2, 2026-12-15 from a home network, Chrome 159, only looking at each page, as the benchmark does: **156 of 200 attempts reached the site (78.0%)**, 5 unresolved (up to 80.5%). Judged by claude-opus-5-5 with the benchmark's own prompt, so not directly comparable with its published scores ([results](../detect/results/access/stealthbench.json)).

A plain Chrome on the same network, opened at the same moment with nothing attached while it loaded and only looking, got through on 51 of 200 (25.5%). Where it got through, browserfriend did too on 98.0% of attempts. browserfriend alone got through on 106, plain Chrome alone on 1.

**Stealth Bench V2**, 100 hard sites × 2, 2026-12-15 from a home network, Chrome 159, clicking a captcha's checkbox when one shows, as your agent does by default: **174 of 200 attempts reached the site (87.0%)**. Judged by claude-opus-5-5 with the benchmark's own prompt, so not directly comparable with its published scores ([results](../detect/results/access/stealthbench-agent.json)).
<!-- access:end -->

## Why it passes

| Reason | How |
|---|---|
| **A normal Chrome** | Your installed Chrome, in a visible window, on its own profile. It doesn't announce itself as automated, and there's no "controlled by automated test software" bar. Nothing is faked, so its fingerprint is consistent. |
| **Nothing for pages to detect** | Automation libraries such as Playwright and Puppeteer switch on a Chrome debugging feature that pages can detect. browserfriend never does, and its own scripts run where the page's scripts can't see them. |
| **Human input** | Real mouse and keyboard input, with curved mouse paths and a person's typing rhythm. Setting the pace to 0 removes the pauses, and sites that watch behaviour may notice. |

Detection is an arms race, so no tool can promise never to be flagged. browserfriend doesn't hide your IP address or network.

## Check it yourself

The test runner is open source, in the repository's [detect](../detect/) folder, with every past result. Anyone can run it against the same sites with their own Chrome.
