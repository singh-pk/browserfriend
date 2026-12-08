# Settings

[← Docs](README.md)

Every setting is optional, and the defaults suit most uses. There are two ways to change them:

- **For good:** put the settings you want to change in `~/.browserfriend/settings.json`. Leave out the rest.
- **For one session:** ask your agent, for example "set the pace to 0 for this session".

Times are in milliseconds. Where a setting is a range, `[low, high]`, a value is picked at random from it each time, the way a person's timing varies.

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
  "browser": { "port": 9230, "kind": "chrome", "executable": "" },
  "timing": {
    "pace": 1,                          // scales every pause and the typing; 0 means no pauses
    "move_step_ms": [6, 16], "move_bend": 0.6,
    "hover_ms": [60, 180], "click_hold_ms": [40, 110],
    "wheel_step_ms": [30, 90], "wheel_spread": 0.15,
    "key_pause_ms": [90, 350], "key_hold_ms": [60, 120],
    "input_ack_ms": 8000,
    "typing": { "wpm": [40, 80], "think_ms": 650, "hold_ms": 85, "interval_ms": [25, 4000] }
  },
  "site_gap_ms": [0, 0],                // wait between page loads on one site
  "captcha_gap_ms": [30000, 90000],     // the wait once a site has shown a captcha
  "guard": "cut",                       // cut, stop or off
  "program": { "time_ms": 120000, "calls": 100, "result": 100000, "parallel": 4 },
  "features": { "session": false, "network": false, "console": false } // off unless you turn them on
}
```

## Pace

`timing.pace` scales every pause: moving the mouse, hovering, clicking, scrolling and typing.

| `pace` | Effect |
|---|---|
| `1` (default) | A person's pace. Typing runs at 40–80 words per minute, with a natural rhythm and short pauses to think. |
| `0.5` | Twice as fast. |
| `0` | No pauses. As fast as other browser MCP servers ([comparison](comparison.md)), but sites that watch behaviour may notice. |

The other `timing` settings shape the movement itself, such as how far the mouse path bends (`move_bend`) or how long a key is held down (`key_hold_ms`). Typing also varies the way a person's does: common letter pairs come faster, it warms up at the start and slows a little over long text.

## Per-site pacing

| Setting | Default | What it does |
|---|---|---|
| `site_gap_ms` | `[0, 0]` | Wait between page loads on the same site. Set it to something like `[2000, 6000]` for sites that limit how often you can load pages. |
| `captcha_gap_ms` | `[30000, 90000]` | Once a site has shown a captcha, wait this long between its page loads instead. |

## Prompt-injection guard

Some web pages hide instructions meant for AI agents. The guard decides what happens when a page's text speaks to your agent:

| `guard` | What happens |
|---|---|
| `cut` (default) | The text is removed, and your agent is told the page tried. |
| `stop` | The read fails, and your agent is told to ask you. |
| `off` | No scanning. |

More in [Security](../SECURITY.md#prompt-injection).

## Program limits

Each program your agent sends is held to these limits:

| Setting | Default | Limit |
|---|---|---|
| `program.time_ms` | `120000` | How long one program can run, two minutes |
| `program.calls` | `100` | How many browser functions one program can call |
| `program.result` | `100000` | How large its result can be, in bytes |
| `program.parallel` | `4` | How many reads `batch` runs at once |

They take effect the next time browserfriend starts.

## Browser

| Setting | Default | What it does |
|---|---|---|
| `browser.kind` | `chrome` | Which browser to use: `chrome`, `edge`, `brave` or `chromium` |
| `browser.executable` | | The path of a browser program to use instead |
| `browser.port` | `9230` | The port browserfriend uses to control its browser, open only to your own computer. If another program has it, browserfriend picks a free one and saves it here. |

They take effect the next time browserfriend starts.

## Features

These are off unless you turn them on, so a session that doesn't use them pays nothing for them. Turn them on in `settings.json`; they take effect in the next session.

| Feature | What it adds | What it costs |
|---|---|---|
| `session` | Your agent can bring a tab to the front for you, for a captcha or a sign-in, and leave it open when the session ends (`park`). It can also close its tabs when it's done (`finish`), and the browser too if the session opened it and nothing is left open for you. | Two more lines for your agent to read each turn |
| `network` | Each tab records its latest 500 requests. Your agent can list them (`requests`) and read a response (`body`), and it's told when a request fails. | Chrome keeps up to 16 MB of responses per tab. The bot-detection tests pass with it on. |
| `console` | Your agent can read what pages printed to their consoles (`console`), and it's told when a page throws an error. Objects show as `[object Object]`. | Chrome keeps a log file in the profile, started afresh each time the browser starts. It takes effect when the browser next starts. |
