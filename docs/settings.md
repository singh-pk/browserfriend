# Settings

[← Docs](README.md)

Every setting is optional, and the defaults suit most uses. There are two ways to change them:

- **For good:** put any part of the settings below in `~/.browserfriend/settings.json`.
- **For one session:** ask the agent. It calls `bf.settings({...})` with just the part to change, such as `bf.settings({timing: {pace: 0}})`.

Durations are in milliseconds. A `[low, high]` range is drawn at random each time.

- [All settings and their defaults](#all-settings-and-their-defaults)
- [Pace](#pace)
- [Per-site pacing](#per-site-pacing)
- [Prompt-injection guard](#prompt-injection-guard)
- [Program limits](#program-limits)
- [Browser](#browser)
- [Features](#features)

## All settings and their defaults

```jsonc
{
  "browser": {"port": 9230, "kind": "chrome", "executable": ""},
  "timing": {
    "pace": 1,                          // scales every pause and the typing; 0 means no pauses
    "move_step_ms": [6, 16], "move_bend": 0.6,
    "hover_ms": [60, 180], "click_hold_ms": [40, 110],
    "wheel_step_ms": [30, 90], "wheel_spread": 0.15,
    "key_pause_ms": [90, 350], "key_hold_ms": [60, 120],
    "input_ack_ms": 8000,
    "typing": {"wpm": [40, 80], "think_ms": 650, "hold_ms": 85, "interval_ms": [25, 4000]}
  },
  "site_gap_ms": [0, 0],                // wait between page loads on one site
  "captcha_gap_ms": [30000, 90000],     // the wait once a site has shown a captcha
  "guard": "cut",                       // cut, stop or off
  "program": {"time_ms": 120000, "calls": 100, "result": 100000, "parallel": 4},
  "features": {"session": false, "network": false, "console": false} // parts that are off unless asked for
}
```

## Pace

`timing.pace` scales every pause: mouse movement, hovering, clicks, scrolling and typing.

| `pace` | Effect |
|---|---|
| `1` (default) | A person's pace. Typing runs at 40–80 words per minute, with a natural rhythm and short thinking pauses. |
| `0.5` | Twice as fast. |
| `0` | No pauses. As fast as other browser MCP servers ([benchmark](comparison.md)), but behavioural bot checks may notice. |

The other `timing` values shape the movement itself, such as how far the mouse path bends (`move_bend`) and how long a key is held (`key_hold_ms`). The full typing model, with digraphs, warm-up and fatigue, is documented in [`humanize.Style`](https://pkg.go.dev/github.com/singh-pk/browserfriend/humanize#Style).

## Per-site pacing

| Setting | Default | What it does |
|---|---|---|
| `site_gap_ms` | `[0, 0]` | Wait between page loads on the same site. Set it to something like `[2000, 6000]` for sites that limit request rates. |
| `captcha_gap_ms` | `[30000, 90000]` | Once a site has shown a captcha, use this wait between its page loads instead. |

## Prompt-injection guard

| `guard` | What happens when page text addresses AI agents |
|---|---|
| `cut` (default) | The text is removed, and the agent is told the page tried. |
| `stop` | The read fails, and the agent is told to ask you. |
| `off` | No scanning. |

More in [SECURITY.md](../SECURITY.md#prompt-injection).

## Program limits

| Setting | Default | Limit on one program |
|---|---|---|
| `program.time_ms` | `120000` | Total run time, calls included |
| `program.calls` | `100` | Number of `bf` calls |
| `program.result` | `100000` | Size of the result, in bytes |
| `program.parallel` | `4` | Calls `bf.batch` runs at once |

Program limits take effect on the next start.

## Browser

| Setting | Default | What it does |
|---|---|---|
| `browser.kind` | `chrome` | `chrome`, `edge`, `brave` or `chromium` |
| `browser.executable` | | The path of a browser program to run instead |
| `browser.port` | `9230` | The local debugging port, bound to 127.0.0.1 only. If another program has the port, browserfriend moves to a free one and saves it here. |

Browser settings take effect on the next start.

## Features

Some parts are off unless you turn them on, so a session that doesn't need them pays nothing for them: their functions stay out of the agent's description, and the browser does no extra work. Turn them on in `settings.json`. They take effect in the next session; `bf.settings` can't change them.

| Feature | What it adds | What it costs when on |
|---|---|---|
| `session` | `park({tab?})` brings a tab to the front for you, such as to sign in or solve a captcha, and leaves it open when the session ends. `finish()` closes the session's tabs, and the browser when the session started it and nothing is left open for you. | Two lines in the description |
| `network` | Every tab records its latest 500 requests. `requests({tab?})` lists them (method, status, type, size, error, URL); `body({id})` reads a response, with JSON parsed. When a request fails, the next result says so. | The DevTools `Network` domain in every tab, and up to 16 MB of responses per tab kept by Chrome |
| `console` | `console()` lists what pages printed to their consoles since the last call, with uncaught errors. The next result says when a page threw. Objects print as `[object Object]`, as Chrome's log writes them. | Chrome keeps its log in the profile (`chrome_debug.log`, started afresh each launch). It takes effect when the browser next starts. |
