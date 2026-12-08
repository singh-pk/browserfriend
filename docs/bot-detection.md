# Bot detection

[← Docs](README.md)

Websites that turn away bots look for signs of automation. browserfriend is built to show none, and it's checked against 9 public bot-detection sites, the same ones people use to test their own browsers. **See the [latest results](../README.md#bot-detection).**

- [How the sites are tested](#how-the-sites-are-tested)
- [What the results mean](#what-the-results-mean)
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

## Why it passes

| Reason | How |
|---|---|
| **A normal Chrome** | Your installed Chrome, in a visible window, on its own profile. It doesn't announce itself as automated, and there's no "controlled by automated test software" bar. Nothing is faked, so its fingerprint is consistent. |
| **Nothing for pages to detect** | Automation libraries such as Playwright and Puppeteer switch on a Chrome debugging feature that pages can detect. browserfriend never does, and its own scripts run where the page's scripts can't see them. |
| **Human input** | Real mouse and keyboard input, with curved mouse paths and a person's typing rhythm. Setting the pace to 0 removes the pauses, and sites that watch behaviour may notice. |

Detection is an arms race, so no tool can promise never to be flagged. browserfriend doesn't hide your IP address or network.

## Check it yourself

The test runner is open source, in the repository's [detect](../detect/) folder, with every past result. Anyone can run it against the same sites with their own Chrome.
