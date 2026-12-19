# Settings

[← Docs](README.md)

Every setting is optional, and the defaults suit most uses. There are two ways to change them:

- **For good:** put the settings you want to change in `~/.browserfriend/settings.json`. Leave out the rest. It's plain JSON, so leave out the `//` comments shown below. If you start browserfriend with `--home`, or a project's [config file](embedding.md) names a `home`, the file is `settings.json` in that folder.
- **For one session:** ask your agent, for example "set the pace to 0 for this session".

Times are in milliseconds. Where a setting is a range, `[low, high]`, a value is picked at random each time, the way a person's timing varies: mostly between low and high, never below half of low or above twice high. `[0, 0]` means none; a range can't start at 0 otherwise.

- [Main settings and their defaults](#main-settings-and-their-defaults)
- [Pace](#pace)
- [Per-site pacing](#per-site-pacing)
- [Prompt-injection guard](#prompt-injection-guard)
- [Focus](#focus)
- [Passwords](#passwords)
- [Captchas](#captchas)
- [Sites](#sites)
- [Uploads and downloads](#uploads-and-downloads)
- [Tabs](#tabs)
- [Program limits](#program-limits)
- [Browser](#browser)
- [Features](#features)
- [What's checked](#whats-checked)

## Main settings and their defaults

```jsonc
{
  "browser": { "port": 9230, "kind": "chrome", "executable": "" },
  "timing": {
    "pace": 1,                          // scales every pause and the typing; 0 means no pauses
    "move_step_ms": [6, 16], "move_bend": 0.6,
    "hover_ms": [60, 180], "click_hold_ms": [40, 110],
    "wheel_step_ms": [30, 90], "wheel_spread": 0.15,
    "key_pause_ms": [90, 350], "key_hold_ms": [60, 120],
    "look_ms": [1500, 5000],            // how long what a page showed is looked over before the next click or next()
    "skim_ms": [600, 2000],             // how long a screen is skimmed before the next scroll
    "input_ack_ms": 8000,               // how long an input can go unanswered before the tab counts as hidden
    "typing": { "wpm": [40, 80], "think_ms": 650, "hold_ms": 85, "interval_ms": [25, 4000] }
  },
  "site_gap_ms": [0, 0],                // wait between page loads on one site
  "captcha_gap_ms": [30000, 90000],     // the wait once a site has shown a captcha
  "guard": "cut",                       // cut, stop or off
  "passwords": "allow",                 // allow, saved (only sign-ins you saved) or refuse typing into password fields
  "captchas": "checkbox",               // checkbox lets the agent click captcha checkboxes; person leaves captchas to you
  "sites": { "allow": [], "confirm": [], "ask": "session" }, // the only sites the agent may visit, sites where changes wait for your yes, and how long a yes lasts
  "uploads": "any", "upload_folders": [], // any, folders (only from upload_folders) or refuse
  "downloads": "refuse",                // refuse, or allow into the downloads folder in the home
  "return_focus": true,                 // on macOS, give your focus back when a page's pop-up takes it
  "tabs": { "max": 5, "idle_minutes": 10, "open": "window" }, // the session's own tabs at once, when an unused one closes, and where a new one opens
  "program": { "time_ms": 120000, "calls": 100, "result": 100000, "parallel": 4 },
  "features": { "session": false, "network": false, "console": false } // off unless you turn them on
}
```

## Pace

`timing.pace` scales every pause: moving the mouse, hovering, clicking, scrolling and typing. It scales looking too: before a click or `next`, what the page last showed stays on screen for `timing.look_ms`, counted from when it showed, so time your agent spent thinking counts. Before a scroll, the screen stays up for the shorter `timing.skim_ms`.

| `pace` | Effect |
|---|---|
| `1` (default) | A person's pace. Typing runs at 40–80 words per minute, with a natural rhythm and short pauses to think. |
| `0.5` | Twice as fast. |
| `0` | No pauses in input. About as fast as other browser MCP servers ([comparison](comparison.md)), but sites that watch behaviour may notice. The waits between pages on one site ([per-site pacing](#per-site-pacing)) still apply. |

The other `timing` settings shape the movement itself, such as how far the mouse path bends (`move_bend`) or how long a key is held down (`key_hold_ms`). Typing also varies the way a person's does: common letter pairs come faster, it warms up at the start and slows a little over long text.

`timing.typing` has more keys for fine-tuning, such as `hold_bounds_ms`, `min_up_ms` and the rhythm factors (`digraph`, `word_start`, `think_sentence` and others). They're listed in [`humanize.Style`](https://pkg.go.dev/github.com/singh-pk/browserfriend/humanize#Style).

`timing.input_ack_ms` is how long browserfriend waits for the browser to take a click or a key. Chrome doesn't take input in a tab that's behind another tab of its window, so when an input is still unanswered after this long, browserfriend restores the window in case it was minimised. If the tab is behind another tab of its window, it fails at once, saying so; otherwise it sends the input once more, and fails if that goes unanswered too.

## Per-site pacing

| Setting | Default | What it does |
|---|---|---|
| `site_gap_ms` | `[0, 0]` | Wait between page loads on the same site. Set it to something like `[2000, 6000]` for sites that limit how often you can load pages. Agents running at once share the wait, so two of them on one site load its pages no faster than one would. |
| `captcha_gap_ms` | `[30000, 90000]` | Once a site has shown a captcha, wait this long between its page loads instead, for the next hour. A captcha one agent meets slows every agent on that site. |

Clicks wait for the gap too when they'd load a page, such as a link or a form's submit button, and so does `next`. Any page that loads after a click counts toward the gap on its site.

## Prompt-injection guard

Some web pages hide instructions meant for AI agents. The guard decides what happens when a page's text speaks to your agent:

| `guard` | What happens |
|---|---|
| `cut` (default) | The text is removed, and your agent is told the page tried. |
| `stop` | The read fails, and your agent is told to ask you. |
| `off` | No scanning. |

More in [Security](../SECURITY.md#prompt-injection).

## Focus

browserfriend opens its windows without taking your focus. A page can still take it: when a page opens a pop-up window, such as a sign-in or an application form, Chrome brings that window to the front. On macOS it does this once you've used that browser yourself, for example to sign in, and nothing in Chrome turns it off.

With `return_focus` on (the default), browserfriend watches while each action runs. If its browser comes to the front, it gives the focus straight back to the app you were using, so you may see a brief flicker but keep working where you were. It leaves the focus alone when you were already using that browser, and `park`, which brings a tab forward for you on purpose, isn't affected. It uses macOS's own app switching and sends no commands to your apps, so it needs no permission.

Set `"return_focus": false` to let pop-ups come to the front. This setting only has an effect on macOS.

## Passwords

| `passwords` | What happens |
|---|---|
| `allow` (default) | `type` types into any field, so an agent can sign in with details you gave it. |
| `saved` | `type` types only passwords you [saved](usage.md#signing-in) with `browserfriend password add`, which the agent never sees. A password the agent knows is refused. |
| `refuse` | `type` refuses a field that takes a password, saved passwords too, and the agent is told to ask you to type it. |

A field that takes a password is a password input, or a field that asks for a current or new password.

A saved password is typed only into a field that takes one, on a page of the site it was saved for, in a document of that site too: never into a page that frames the site. After it's typed, it's cut from everything browserfriend returns, such as code with `query` that reads the form. Code could still read it in another form, so for the strongest guard, combine it with [`sites.allow`](#sites).

`passwords` is set only in `settings.json`. The agent can't change it through `settings`, so a page that talks the agent round can't turn a refusal off. A program that embeds browserfriend can set it for its users.

`refuse` covers `type`. Code your agent runs with `query` can still set a field's value directly, so treat `refuse` as a guard against mistakes and tricked agents, not as a lock.

## Captchas

| `captchas` | What happens |
|---|---|
| `person` | A captcha is yours. Snapshots leave its frame out, and your agent is told the page shows a captcha so it can ask you to solve it. |
| `checkbox` (default) | Your agent sees the checkbox of a captcha that asks for one and can click it like any control: Cloudflare Turnstile, reCAPTCHA's "I'm not a robot" and hCaptcha's checkbox. The click is a person's: a mouse path, a pause, a press. If the captcha then shows a picture puzzle, that stays yours: puzzle frames are never read. |

`captchas` is set only in `settings.json`, like `passwords`: whether your agent clicks captchas is your decision, not one a page can talk it into.

## Sites

Two lists keep an agent working in your accounts to what you intend. Both are empty by default, which means no limits.

| Setting | What happens |
|---|---|
| `sites.allow` | The only sites your agent's tabs load pages from. Opening a page elsewhere fails, and a link, a redirect or a form that leads elsewhere is stopped, leaving the page as it was. A window a page opens on another site is closed. |
| `sites.confirm` | Sites where sending a change waits for your yes: a form sent, a payment, anything other than reading. Your AI app asks you the first time in a session; after a yes, the agent does the step again. After a no, changes on that site stay stopped for the session. |
| `sites.ask` | How long a yes lasts: `session` (default) for the rest of the session, or `each` for the next program only, so every change asks you again. |

A site covers its subdomains: `bank.com` covers `www.bank.com` and `pay.bank.com`. Name sites without `https://` or a path:

```json
{ "sites": { "allow": ["shop.com", "bank.com"], "confirm": ["bank.com"] } }
```

With both lists, put a site in `confirm` into `allow` too, or its pages won't load at all.

The browser itself stops the requests, so the rules hold whether a change comes from a click, a key, the page's own script or code your agent runs with `query`. A change sent from a payment form that another site embeds in the page is stopped too.

Asking you needs an AI app that can show you a question from a tool. If yours can't, or you run programs with `browserfriend run`, a change on a `confirm` site stays stopped, and your agent is told to tell you. To let changes through, take the site off `confirm`.

`sites` is set only in `settings.json`, like `passwords`, so a page that talks the agent round can't change it.

What `sites` doesn't do:

- It isn't a firewall. A page on an allowed site can still load images and scripts from other sites, and send them what it read. `allow` decides which pages your agent visits, not what those pages fetch.
- A window a page opens is checked when the action that opened it ends, so it may have loaded one page before it's closed.
- Reading a `confirm` site is never stopped, so a site that makes changes on a plain visit to a link isn't covered. Neither is a message sent over a connection the page keeps open (a WebSocket), nor a request from a service worker.

## Uploads and downloads

| Setting | What happens |
|---|---|
| `uploads` | Which files `upload` may put on a page: `any` file you can read (default), only files inside `upload_folders`, or none (`refuse`), when the agent is told to ask you to pick the file yourself. |
| `upload_folders` | With `uploads` set to `folders`, the folders files may come from, as full paths or starting with `~/`, such as `["~/Documents/job"]`. A link inside them that points elsewhere doesn't count. |
| `downloads` | A file a page sends to be saved: `refuse` (default) stops it, and the agent is told to ask you. `allow` saves it in the `downloads` folder in the home, `~/.browserfriend/downloads`, and tells the agent where. |

`downloads` applies to the whole browserfriend browser while your agent's session is connected, so it covers files you download in its window yourself then too.

All three are set only in `settings.json`: which of your files leave your computer, and what lands on it, is your decision.

## Tabs

Each `open` without a tab opens a new window, so an agent that never closes its tabs would leave windows piling up. browserfriend tidies them:

| Setting | Default | What happens |
|---|---|---|
| `tabs.max` | `5` | The most tabs the session keeps open of its own. An `open` beyond that closes the one used longest ago. |
| `tabs.idle_minutes` | `10` | A session tab unused this long is closed; `0` never closes one. When the session has none of its own left, the browser browserfriend started closes too, unless something is open for you. The next `open` starts it again. `browserfriend run`'s background session ends after as long without a program. |
| `tabs.open` | `window` | Where `open` puts a new tab: a window of its own (`window`), or a tab in the browser's window (`tab`). A window of its own keeps working when other windows cover it. With `tab`, an action on a tab behind another brings it to the front first. |

Each closing is noted in the agent's next result, such as "closed t2: unused for 10 minutes". A tab counts as used when a function works on it. A tab handed to you, with `park` or by the program that embeds browserfriend, never counts and is never closed.

## Program limits

Each program your agent sends is held to these limits:

| Setting | Default | Limit |
|---|---|---|
| `program.time_ms` | `120000` | How long one program can run, two minutes |
| `program.calls` | `100` | How many browser functions one program can call |
| `program.result` | `100000` | How large its result can be, in bytes |
| `program.parallel` | `4` | How many functions `batch` runs at once |

Set them in `settings.json`. They take effect the next time browserfriend starts.

## Browser

| Setting | Default | What it does |
|---|---|---|
| `browser.kind` | `chrome` | Which browser to use: `chrome`, `edge`, `brave` or `chromium` |
| `browser.executable` | | The path of a browser program to use instead |
| `browser.port` | `9230` | The port browserfriend uses to control its browser, open only to your own computer. If another program has it, browserfriend picks a free one and saves it here. |

Set them in `settings.json`. They take effect the next time browserfriend starts.

browserfriend looks for the browser where each kind is normally installed. An `executable` that doesn't exist is skipped, and `kind` is used instead. On Windows, `chromium` has no standard place, so it needs `executable`. If no browser is found, browserfriend says so and asks for `executable`.

## Features

These are off unless you turn them on, so a session that doesn't use them pays nothing for them. Turn them on in `settings.json`; they take effect in the next session.

| Feature | What it adds | What it costs |
|---|---|---|
| `session` | Your agent can bring a tab to the front for you, for a captcha or a sign-in, and leave it open when the session ends (`park`). It can also close its tabs when it's done (`finish`), and the browser too if the session opened it and nothing is left open for you. | Two more lines for your agent to read each turn |
| `network` | Each tab records its latest 500 requests. Your agent can list them (`requests`) and read a response (`body`), and it's told when a request fails. | Chrome keeps up to 16 MB of responses per tab. The bot-detection tests pass with it on. |
| `console` | Your agent can read what pages printed to their consoles (`console`), and it's told when a page throws an error. Objects show as `[object Object]`. | Chrome keeps a log file in the profile, started afresh each time the browser starts. It takes effect when the browser next starts. |

## What's checked

browserfriend checks the settings when it starts and on every change. It refuses:

- a key it doesn't know, such as a misspelled one, and naming it
- a range whose low is below 0 or above its high, or that starts at 0 without being `[0, 0]`
- a `pace` below 0, an `input_ack_ms` or a typing speed of 0
- a `guard` other than `cut`, `stop` or `off`, a `passwords` other than `allow`, `saved` or `refuse`, or a `captchas` other than `checkbox` or `person`
- a `browser.kind` it doesn't know, or a `port` outside 1 to 65535
- a site in `sites` that isn't a plain lowercase name such as `bank.com`
- an `uploads`, `downloads`, `sites.ask` or `tabs.open` value it doesn't know, `uploads` set to `folders` with no `upload_folders`, or a folder that isn't a full path
- a `tabs.max` of 0, a negative `tabs.idle_minutes`, or program limits of 0

If `settings.json` has a mistake, browserfriend doesn't start and says what's wrong. A change your agent asks for that has a mistake changes nothing.
