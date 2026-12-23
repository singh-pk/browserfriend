# Settings

[← Docs](README.md)

Every setting, its default, and whether your agent can change it. The defaults suit most uses, so change only what you need.

- [Changing a setting](#changing-a-setting)
- [At a glance](#at-a-glance)
- [Pace](#pace)
- [Fine-tuning the timing](#fine-tuning-the-timing)
- [Per-site pacing](#per-site-pacing)
- [Prompt-injection guard](#prompt-injection-guard)
- [Tabs](#tabs)
- [Focus](#focus)
- [Passwords](#passwords)
- [Captchas](#captchas)
- [Sites](#sites)
- [Uploads and downloads](#uploads-and-downloads)
- [Screenshots](#screenshots)
- [Program limits](#program-limits)
- [Browser](#browser)
- [Features](#features)

## Changing a setting

**For good,** put the settings you want to change in `~/.browserfriend/settings.json` and leave out the rest.

```json
{
  "timing": { "pace": 0.5 },
  "site_gap_ms": [2000, 6000],
  "sites": { "allow": ["shop.com", "bank.com"] }
}
```

If you start browserfriend with `--home`, or a project's [config file](commands.md#a-projects-config-file) names a `home`, the file is `settings.json` in that folder.

**For one session,** ask your agent, for example "set the pace to 0 for this session". Your agent can change pacing, the guard, tabs and focus this way. The settings that guard your accounts and files are set only in `settings.json`, so a page that talks your agent round can't change them.

**Times** are in milliseconds. A range such as `[1500, 5000]` is drawn at random each time, the way a person's timing varies. It's mostly between the two numbers, and never below half the first or above twice the second. `[0, 0]` means none, and no other range can start at 0.

**Mistakes are refused.** If `settings.json` has a key browserfriend doesn't know, such as a misspelled one, or a value out of range, browserfriend doesn't start and says what's wrong. A change your agent asks for that has a mistake changes nothing.

## At a glance

| Setting | Default | Agent can change |
|---|---|---|
| [`timing.pace`](#pace) | `1` | Yes |
| [`timing.look_ms`](#pace) | `[1500, 5000]` | Yes |
| [`timing.skim_ms`](#pace) | `[600, 2000]` | Yes |
| [`timing.typing.wpm`](#pace) | `[40, 80]` | Yes |
| [Other `timing` keys](#fine-tuning-the-timing) | Below | Yes |
| [`site_gap_ms`](#per-site-pacing) | `[0, 0]` | Yes |
| [`captcha_gap_ms`](#per-site-pacing) | `[30000, 90000]` | Yes |
| [`guard`](#prompt-injection-guard) | `"cut"` | Yes |
| [`tabs.max`](#tabs) | `5` | Yes |
| [`tabs.idle_minutes`](#tabs) | `10` | Yes |
| [`tabs.open`](#tabs) | `"window"` | Yes |
| [`return_focus`](#focus) | `true` | Yes |
| [`passwords`](#passwords) | `"allow"` | No |
| [`captchas`](#captchas) | `"checkbox"` | No |
| [`sites.allow`](#sites) | `[]` | No |
| [`sites.confirm`](#sites) | `[]` | No |
| [`sites.ask`](#sites) | `"session"` | No |
| [`uploads`](#uploads-and-downloads) | `"any"` | No |
| [`upload_folders`](#uploads-and-downloads) | `[]` | No |
| [`downloads`](#uploads-and-downloads) | `"refuse"` | No |
| [`screenshots`](#screenshots) | `"file"` | No |
| [`program.time_ms`](#program-limits) | `120000` | No, on restart |
| [`program.calls`](#program-limits) | `100` | No, on restart |
| [`program.result`](#program-limits) | `100000` | No, on restart |
| [`program.parallel`](#program-limits) | `4` | No, on restart |
| [`browser.kind`](#browser) | `"chrome"` | No, on restart |
| [`browser.executable`](#browser) | `""` | No, on restart |
| [`browser.port`](#browser) | `9230` | No, on restart |
| [`features.session`](#features) | `false` | No, next session |
| [`features.network`](#features) | `true` | No, next session |
| [`features.console`](#features) | `true` | No, next session |
| [`features.capture`](#features) | `true` | No, next session |

"On restart" means the change takes effect the next time browserfriend starts. "Next session" means the next time your agent connects.

## Pace

`timing.pace` scales every pause, from moving the mouse and clicking to scrolling and typing.

| `pace` | Effect |
|---|---|
| `1` (default) | A person's pace. Typing runs at 40 to 80 words per minute, with a natural rhythm and short pauses to think. |
| `0.5` | Twice as fast. |
| `0` | No pauses in input. About as fast as [other browser MCP servers](comparison.md), but sites that watch behaviour may notice. [Per-site pacing](#per-site-pacing) still applies. |

Pace scales looking at a page too. Before a click or `next`, what the page last showed stays on screen for `timing.look_ms`. It's counted from when the page showed it, so time your agent spent thinking counts. Before a scroll, the shorter `timing.skim_ms` applies.

`timing.typing.wpm` sets the typing speed in words per minute. Typing also varies the way a person's does. Common letter pairs come faster, it warms up at the start and it slows a little over long text.

## Fine-tuning the timing

These shape each movement. Most people never change them.

| Setting | Default | What it does |
|---|---|---|
| `timing.move_step_ms` | `[6, 16]` | Time between the pointer's steps along its path |
| `timing.move_bend` | `0.6` | How far the path bends, as a fraction of its length |
| `timing.hover_ms` | `[60, 180]` | Time on the target before pressing |
| `timing.click_hold_ms` | `[40, 110]` | How long the button stays down |
| `timing.wheel_step_ms` | `[30, 90]` | Time between the steps of one scroll |
| `timing.wheel_spread` | `0.15` | How much each scroll step's size varies, as a fraction |
| `timing.key_pause_ms` | `[90, 350]` | Pause before pressing a named key such as Enter |
| `timing.key_hold_ms` | `[60, 120]` | How long a named key stays down |
| `timing.typing.think_ms` | `650` | The usual pause to think between words and sentences |
| `timing.typing.hold_ms` | `85` | How long a typed key usually stays down |
| `timing.typing.interval_ms` | `[25, 4000]` | The shortest and longest gap between typed keys |
| `timing.input_ack_ms` | `8000` | How long a click or key can go unanswered before browserfriend checks the window |

`timing.typing` has more keys for the rhythm, such as `digraph`, `word_start` and `think_sentence`. They're listed in [`humanize.Style`](https://pkg.go.dev/github.com/singh-pk/browserfriend/humanize#Style).

Chrome doesn't take input in a tab that's behind another tab of its window. So when a click or key is still unanswered after `input_ack_ms`, browserfriend restores the window in case it was minimised. If the tab is behind another tab, the action fails and says so. Otherwise browserfriend sends the input once more, and fails if that goes unanswered too.

## Per-site pacing

| Setting | Default | What it does |
|---|---|---|
| `site_gap_ms` | `[0, 0]` | Wait between page loads on the same site. Try `[2000, 6000]` for sites that limit how often you load pages. |
| `captcha_gap_ms` | `[30000, 90000]` | Once a site has shown a captcha, wait this long between its page loads instead, for the next hour. |

Agents running at once share these waits. Two agents on one site load its pages no faster than one would, and a captcha one agent meets slows every agent on that site.

A click that loads a page, such as a link or a submit button, waits for the gap too, and so does `next`.

## Prompt-injection guard

Some pages hide instructions meant for AI agents. `guard` decides what happens when a page's text speaks to your agent.

| `guard` | What happens |
|---|---|
| `cut` (default) | The text is removed, and your agent is told the page tried. |
| `stop` | The read fails, and your agent is told to ask you. |
| `off` | No scanning. |

More in [Security](../SECURITY.md#prompt-injection).

## Tabs

Each `open` without a tab opens a new window. browserfriend tidies them, so windows don't pile up when an agent never closes its tabs.

| Setting | Default | What it does |
|---|---|---|
| `tabs.max` | `5` | The most tabs the session keeps open. An `open` beyond that closes the one used longest ago. |
| `tabs.idle_minutes` | `10` | A tab unused this long is closed. `0` never closes one. It's also how long [`browserfriend run`](shell.md#ending-the-session) waits before its session ends. |
| `tabs.open` | `"window"` | Where `open` puts a new tab. `window` gives it a window of its own, which keeps working when other windows cover it. `tab` puts it in the browser's window, and an action on a tab behind another brings it to the front first. |

A tab counts as used when a function works on it. Your agent's next result notes each closing, such as "closed t2: unused for 10 minutes". A tab handed to you, with `park` or by a program that embeds browserfriend, is never closed.

When the session has no tabs left, the browser browserfriend started closes too, unless something is open for you. The next `open` starts it again.

## Focus

browserfriend opens its windows without taking your focus. A page can still take it. When a page opens a pop-up, such as a sign-in or an application form, Chrome brings that window to the front. On macOS this happens once you've used that browser yourself, and nothing in Chrome turns it off.

With `return_focus` on, the default, browserfriend gives the focus straight back to the app you were using. You may see a brief flicker, but you keep working where you were. It leaves the focus alone when you were already in that browser, and when `park` brings a tab forward for you on purpose.

If you switch to that browser yourself while it works, with a click or ⌘-Tab, the browser stays in front. browserfriend tells your switch apart from a pop-up because you used the mouse or keyboard just before and no new window opened. It needs no permission, because it uses macOS's own app switching and sends nothing to your apps.

Set `"return_focus": false` to let pop-ups come to the front. The setting has an effect only on macOS.

## Passwords

| `passwords` | What happens |
|---|---|
| `allow` (default) | `type` types into any field, so your agent can sign in with details you gave it. |
| `saved` | `type` types only passwords you [saved](usage.md#signing-in) with `browserfriend password add`, which your agent never sees. A password your agent knows is refused. |
| `refuse` | `type` refuses any field that takes a password, saved ones too, and your agent is told to ask you to type it. |

A field takes a password when it's a password input, or when it asks for a current or new password.

A saved password is typed only into such a field, on a page of the site it was saved for. It's never typed into another site's page that frames that site. Once typed, it's cut from everything browserfriend returns. A program could still read it some other way, so for the strongest guard, pair `saved` with [`sites.allow`](#sites).

`refuse` covers `type`. A program can still set a field's value with `query`, so treat `refuse` as a guard against mistakes and tricked agents, not as a lock.

## Captchas

| `captchas` | What happens |
|---|---|
| `checkbox` (default) | Your agent sees a captcha's checkbox and clicks it the way a person would, with a mouse path, a pause and a press. This covers Cloudflare Turnstile, reCAPTCHA's "I'm not a robot" and hCaptcha's checkbox. |
| `person` | Every captcha is yours. Snapshots leave its frame out, and your agent is told the page shows one so it can ask you. |

A picture puzzle is always yours, whichever you choose. browserfriend never reads a puzzle's frame. [When it needs you](usage.md#when-it-needs-you) has more.

## Sites

Two lists keep an agent working in your accounts to what you intend. Both are empty by default, which means no limits.

| Setting | What it does |
|---|---|
| `sites.allow` | The only sites your agent's tabs load pages from. Opening a page elsewhere fails, and a link, redirect or form that leads elsewhere is stopped. A window a page opens on another site is closed. |
| `sites.confirm` | Sites where sending a change waits for your yes. A change is anything other than reading, such as a form sent or a payment. Your AI app asks you the first time in a session, and after a no, changes on that site stay stopped for the session. |
| `sites.ask` | How long a yes lasts. `session` keeps it for the rest of the session, and `each` keeps it for the next program only. |

Name sites without `https://` or a path. A site covers its subdomains, so `bank.com` covers `www.bank.com` and `pay.bank.com`.

```json
{ "sites": { "allow": ["shop.com", "bank.com"], "confirm": ["bank.com"] } }
```

With both lists, put each `confirm` site in `allow` too, or its pages won't load at all.

The browser itself stops the requests. So the rules hold whether a change comes from a click, a key, the page's own script or a program's `query`, and a payment form another site embeds in the page is stopped too.

Asking needs an AI app that can show you a question from a tool. If yours can't, or you run programs with `browserfriend run`, a change on a `confirm` site stays stopped and your agent is told to tell you.

What `sites` doesn't cover.

- It isn't a firewall. A page on an allowed site can still load images and scripts from other sites, and send them what it read.
- A window a page opens is checked when the action that opened it ends, so it may load one page before it's closed.
- Reading a `confirm` site is never stopped, so a site that makes a change on a plain visit isn't covered. Neither are WebSocket messages or a service worker's requests.

## Uploads and downloads

| Setting | What it does |
|---|---|
| `uploads` | Which files `upload` may put on a page. `any` allows any file you can read. `folders` allows only files inside `upload_folders`. `refuse` allows none, and your agent is told to ask you to pick the file. |
| `upload_folders` | The folders files may come from when `uploads` is `folders`, such as `["~/Documents/job"]`. A link inside them that points elsewhere doesn't count. |
| `downloads` | A file a page sends to be saved. `refuse` stops it and your agent is told to ask you. `allow` saves it in `~/.browserfriend/downloads` and tells your agent where. |

`downloads` covers the whole browser while your agent is connected, including files you download in its window yourself.

## Screenshots

| `screenshots` | What happens |
|---|---|
| `file` (default) | [`screenshot`](functions.md#screenshot) saves the picture for you. browserfriend doesn't put it in what your agent reads. |
| `show` | Your agent can also ask to look at the picture, up to 4 in one program. This suits checking how a page looks. |

The prompt-injection guard reads text, not pictures, so words drawn inside a picture reach your agent unchecked. That's why `show` is yours to turn on. Even then, your agent isn't shown a page whose text the guard would cut, or one with a captcha. Looking at a picture also costs far more tokens than reading the page.

An agent that can open files on your computer can open a saved picture itself, whichever you choose. To rule pictures out, turn the `capture` [feature](#features) off.

## Program limits

| Setting | Default | What it limits |
|---|---|---|
| `program.time_ms` | `120000` | How long one program runs, two minutes by default |
| `program.calls` | `100` | How many browser functions one program calls |
| `program.result` | `100000` | How large a program's result is, in bytes |
| `program.parallel` | `4` | How many calls `batch` runs at once |

## Browser

| Setting | Default | What it does |
|---|---|---|
| `browser.kind` | `"chrome"` | Which browser to use, `chrome`, `edge`, `brave` or `chromium` |
| `browser.executable` | `""` | The path of a browser program to use instead |
| `browser.port` | `9230` | The port browserfriend controls its browser on, open only to your own computer. If another program has it, browserfriend picks a free one and saves it here. |

browserfriend looks for the browser where each kind is normally installed. An `executable` that doesn't exist is skipped in favour of `kind`. On Windows, `chromium` has no standard place, so it needs `executable`.

## Features

All but `session` are on by default. Turn off the ones you don't use, and your agent has fewer lines to read each turn.

```json
{ "features": { "network": false, "console": false } }
```

| Feature | What it adds | What it costs |
|---|---|---|
| `session` | Your agent can bring a tab to the front for you and leave it open when the session ends (`park`). It can also close its tabs when it's done (`finish`), and the browser too if nothing is left open for you. | Two more lines for your agent to read each turn |
| `network` | Each tab records its latest 500 requests. Your agent can list them (`requests`) and read a response (`body`), and it's told when a request fails. | Chrome keeps up to 16 MB of responses per tab. The bot-detection tests still pass. |
| `capture` | Your agent can save a picture of a tab (`screenshot`) and record one as an animated GIF (`record`). Both go in `~/.browserfriend/captures`, and stay until you delete them or ask your agent to (`captures`). | Nothing until it's used. Pages can't tell when it is. |
| `console` | Your agent can read what pages printed to their consoles (`console`), and it's told when a page throws an error. | Chrome keeps a log file in the profile, started afresh with the browser. It takes effect when the browser next starts. |

The functions each feature adds are in [Functions](functions.md#optional-features).
