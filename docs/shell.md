# Running from a shell

[← Docs](README.md)

Run the same programs your agent runs, yourself, from a terminal or a script. browserfriend prints what each program returns.

- [Run a program](#run-a-program)
- [Each run carries on](#each-run-carries-on)
- [Output and exit status](#output-and-exit-status)
- [Ending the session](#ending-the-session)
- [For agents with only a shell](#for-agents-with-only-a-shell)

## Run a program

Give `run` a program in one of three ways.

```sh
npx browserfriend run -e 'bf.open({ url: "example.com" }); return bf.find({ text: "Example" }).matches'
npx browserfriend run program.js         # a program in a file
cat program.js | npx browserfriend run -  # or on standard input
```

It uses the same browser, profile and settings as your agent, so your sign-ins and [saved programs](programs.md#saved-programs) work too.

```sh
npx browserfriend run -e 'return bf.order_status({ order: "1042" })'
```

If you installed with Go, drop `npx` from these commands. [Commands and files](commands.md) lists every command and flag.

## Each run carries on

Each `run` picks up where the last one stopped, in the same tabs, on the same current tab, with each site's pacing kept. So a script can open a page in one step and read it in the next, the way your agent works through a task.

```sh
npx browserfriend run -e 'bf.open({ url: "news.ycombinator.com" })'
npx browserfriend run -e 'return bf.snapshot()'   # the page the last run opened
```

The first `run` starts a small background process that keeps the session between runs.

## Output and exit status

| What | Where it goes |
|---|---|
| A string the program returns | Standard output, as it is |
| A list of records with the same plain fields | Standard output, as CSV |
| Anything else the program returns | Standard output, as JSON |
| Messages along the way, such as a page that needs you | Standard error |
| Why a program failed | Standard error, and `run` exits with status 1 |

A picture your agent asks to look at with `screenshot({ show: true })` can't be printed, so open the file it returns instead.

So a script can pipe the result on, and still tell when something went wrong.

## Ending the session

| To | Do |
|---|---|
| Stop the program that's running | Press Ctrl-C. The next `run` can start straight away |
| End the session and close the browser | Run `npx browserfriend stop` |
| Run one program in a session of its own that ends with it | Add `--once`, as in `npx browserfriend run --once program.js` |

Otherwise the session ends by itself, closing its tabs, after 10 minutes with no `run`. The [`tabs.idle_minutes`](settings.md#tabs) setting changes that.

## For agents with only a shell

An agent that can run commands but has no MCP tools can use browserfriend through `run`. The browserfriend skill teaches it how ([install it](install.md#as-a-skill-for-agents-with-only-a-shell)).

```sh
npx browserfriend skill install
```

`npx browserfriend skill` prints the full guide the skill points to, with every function. `npx browserfriend help` lists every command, and `npx browserfriend version` prints the version.
