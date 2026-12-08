# Bot detection

[← Docs](README.md)

Websites that turn away bots look for signs of automation. browserfriend is built to show none, and we check that against 9 public bot-detection sites. **The latest results are in the [README](../README.md#bot-detection).**

- [How the sites are tested](#how-the-sites-are-tested)
- [What the results mean](#what-the-results-mean)
- [Why it passes](#why-it-passes)
- [Run it yourself](#run-it-yourself)

## How the sites are tested

Each site is visited the way an agent visits it: a `bf` program opens each site in a visible Chrome on a fresh profile, scrolls at the default human pace, and reads the site's verdict. Every [feature](settings.md#features) is on, so none of them shows. On deviceandbrowserinfo's behaviour test it also types into and submits the site's demo login form.

## What the results mean

| Result | Meaning |
|---|---|
| 🟢 human | Nothing flagged |
| 🔴 bot | Something flagged. The site's JSON file lists it |
| ⚪ unknown | The results could not be read, usually because the page layout changed |
| ⚪ unavailable | The site was down |

Each site's JSON file lists every check, anything flagged, and known false alarms. Only the verdicts are kept, never page text, because these pages show the visitor's IP address. Every run is also added to [history.jsonl](../detect/results/history.jsonl), so changes show up over time, for example after a Chrome update.

## Why it passes

| Reason | How |
|---|---|
| **A normal Chrome** | Your installed Chrome on a separate profile, headed, with no automation flags: `navigator.webdriver` is false and there is no "controlled by automated test software" bar. Nothing is patched or spoofed, so the fingerprint stays consistent. |
| **No detectable DevTools domains** | Playwright, Puppeteer and chromedp turn on `Runtime` in every tab, which pages can detect (rebrowser's `runtimeEnableLeak`). browserfriend never turns on Runtime, Console or Log, and its scripts run in an isolated world that page scripts can't see. |
| **Human input** | Real input events with curved mouse paths and human typing rhythm. Setting `timing.pace` to 0 removes the pauses, and behavioural checks may notice that. |

## Run it yourself

You need Chrome and [mise](https://mise.jdx.dev). It takes a few minutes. Leave the Chrome window uncovered while it runs.

```sh
mise run detect                               # every site
mise run detect -- -only creepjs,pixelscan    # some sites
```
