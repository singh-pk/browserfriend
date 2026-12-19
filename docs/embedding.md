# Embedding

[← Docs](README.md)

browserfriend can be a feature of your own project, in any language. The agent sees one tool, under your project's name. It holds browserfriend's functions (open, snapshot, click, type, tabs, settings…) next to your own, so one program calls both:

```js
const jobs = app.jobs({ status: "new" });
app.open({ url: jobs[0].url });
return app.snapshot();
```

The browser functions behave exactly as they do in the `bf` tool: human pacing, per-site gaps, the prompt-injection guard, and the browser's own profile.

- [Any language: your MCP server's tools in the tool](#any-language-your-mcp-servers-tools-in-the-tool)
- [Go: in your own process](#go-in-your-own-process)
- [Go: the packages underneath](#go-the-packages-underneath)
- [Your code drives the browser](#your-code-drives-the-browser)
- [The profile folder](#the-profile-folder)
- [Your tool's description](#your-tools-description)

## Any language: your MCP server's tools in the tool

Write your functions as ordinary tools of an MCP server, with your language's MCP SDK. Then describe your project's tool in a file:

```json
{
  "global": "app",
  "intro": "App finds jobs and applies.",
  "home": "~/.app/browser",
  "servers": {
    "app": { "command": "python", "args": ["-m", "app.server"], "env": {} }
  }
}
```

Save it as, say, `app.browserfriend.json`. It's plain JSON, without comments:

- **`global`:** the tool's name, and what programs call: `app.<function>`.
- **`intro`:** one line before browserfriend's own intro.
- **`home`:** the folder for the browser profile and `settings.json`.
- **`servers`:** `command`, `args` and `env` for each server, as in an MCP client's `mcpServers`.

Each server is a program browserfriend starts: an entry takes only `command`, `args` and `env`. Any other field, such as `cwd` or `url`, is an error, and so is a typo in the file.

Point the MCP client at browserfriend with that file, instead of at your server:

```json
{ "mcpServers": { "app": { "command": "npx", "args": ["-y", "browserfriend", "--config", "/path/to/app.browserfriend.json"] } } }
```

Each of your server's tools becomes a function, `app.<tool>`:

- **Help:** the tool's description is the function's help, and its first line goes in the list of functions, so keep that line short.
- **Arguments** are checked against the tool's input schema before the call.
- **Results:** the tool's text comes back to the program, already parsed if it's JSON. A tool error fails the call with its text.
- **Limits:** the program limits on time, calls and result size cover your functions too.
- **Names** must start with a lowercase letter and use only lowercase letters, digits and `_`. They can't clash with a browserfriend function: if one does, browserfriend says which when it starts. Don't name a tool `batch` or `help`: programs would reach the built-in functions of those names instead.
- **Not screened:** the prompt-injection guard screens page text, not your functions' results. If a function returns text from the web, such as a job posting, screen it yourself. Go projects can use the [`guard`](https://pkg.go.dev/github.com/singh-pk/browserfriend/guard) package.

Your functions add no noticeable time: a call takes a fraction of a millisecond more than a browserfriend function.

## Go: in your own process

Go projects can do the same without a second process:

```go
import (
	"log"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/singh-pk/browserfriend"
	"github.com/singh-pk/browserfriend/codemode"
	"github.com/singh-pk/browserfriend/mcptool"
)

// home, version, ctx, jobsFunc and handleJobs are your project's own.
func main() {
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand {
		os.Exit(codemode.Serve(os.Stdin, os.Stdout, version)) // programs run in this binary, started again
	}

	executable, _ := os.Executable()
	executable, _ = filepath.EvalSymlinks(executable) // the real file, not a link an update moves

	session, err := browserfriend.New(browserfriend.Options{Home: home, Worker: codemode.Command(executable, version)})
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close() // closes this session's tabs, and the browser if this session started it and nothing is left open for the person

	config := session.Config("app")
	config.Intro = "App finds jobs and applies. " + config.Intro
	tool := mcptool.New(config)
	session.AddTo(tool)                     // app.open, app.snapshot, app.click, ...
	mcptool.Add(tool, jobsFunc, handleJobs) // your own functions, in the same tool

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "app", Version: version}, nil)
	tool.Register(mcpServer)
	mcpServer.Run(ctx, &mcp.StdioTransport{})
}
```

`session.Config` gives the tool its settings: browserfriend's intro, the program limits from `settings.json`, and the worker. `session.Import` adds MCP servers' tools, as `--config` does.

If your tool is not an `mcptool.Tool`, `session.Functions()` gives the same functions to register yourself: each has its name, summary, description and input schema, `Act` (it changes a page, the browser or the session's tabs, rather than only reading), and `Run`, which takes the function's JSON arguments. `Run` expects arguments already checked against the input schema, with its defaults filled in, as `mcptool` does. The notes browserfriend adds to a result, such as a failed request or a page error, come through `session.Config(global).Events`. With [`sites.confirm`](settings.md#sites) set, the questions for the person come through `session.Config(global).Questions`: ask the person each one, and give their answer to `Answer` (`mcptool.Yes`, `mcptool.No`, or `mcptool.Unasked` when you can't ask). An `mcptool.Tool` asks through the person's AI app itself.

Each program runs in a separate process with its own memory and time limits, so a runaway program can't take down your server. That process is your own binary, started again with `codemode.WorkerCommand`. Pass the same version to `codemode.Command` and `codemode.Serve`, because a worker from another build is refused.

The full Go API is on [pkg.go.dev](https://pkg.go.dev/github.com/singh-pk/browserfriend).

`Options.Rewrite` changes each address a tab loads before it loads, for example to send a test run's pages to a local stand-in for the web. Leave it unset otherwise.

`Options.Browser` sets the browser the session drives when your program already keeps one somewhere other than `<Home>/profile`. It is a function that returns a [`browser.Config`](https://pkg.go.dev/github.com/singh-pk/browserfriend/browser#Config): the profile folder, session file, port, browser program, and `SavePort`, which records a new port if the browser has to move to one. The session calls it each time it needs the browser, so return your current settings, including a port `SavePort` saved, and make it safe to call from any goroutine. `settings.json` still comes from the home folder, but its `browser` part is ignored. Start, open and close that browser with the same config, through `browser.Ensure`, `browser.Start` and `browser.Close`, so that only one program manages it.

If your own code also works on the session's tabs over its own DevTools connection, `session.TargetID("t1")` gives the browser's id for a tab. `session.Release("t1")` hands a tab to the person: `finish` and `Close` then leave it open, and the session can still read it. `session.Adopt(ctx, targetID)` does the reverse after a restart: it gives a tab that's already open, such as one handed over earlier, a short id in the new session. The tab stays the person's. `Adopt` never starts the browser: when none is running, it returns an error. In a released or adopted tab, a window the session's own action opens still becomes a session tab, while a window the person opens there stays theirs.

## Go: the packages underneath

The functions are built on packages you can also use on their own, for browser work of your own in Go:

| Package | What it does |
|---|---|
| [`browser`](https://pkg.go.dev/github.com/singh-pk/browserfriend/browser) | Starts, finds and closes the session's own Chrome: its profile, port and session file; opens it for the person (`Start`) and ends a session's work in it (`Finish`); reads its console log |
| [`cdp`](https://pkg.go.dev/github.com/singh-pk/browserfriend/cdp) | The DevTools client that never enables Runtime, Log, CSS or Console: tabs, scripts in an isolated world, trusted mouse and key input (click, drag, wheel, type), waits, network requests, handing a tab to the person (`Browser.Park`) |
| [`page`](https://pkg.go.dev/github.com/singh-pk/browserfriend/page) | Acts on elements like a person: scrolls one into view and clear of overlays, then clicks or drags it, found by snapshot ref or CSS selector; takes the snapshot, runs DOM queries, puts files on file inputs |
| [`guard`](https://pkg.go.dev/github.com/singh-pk/browserfriend/guard) | Screens untrusted text for prompt injection and returns a sanitized copy |
| [`humanize`](https://pkg.go.dev/github.com/singh-pk/browserfriend/humanize) | Draws human timing for typing and pauses |
| [`browser/browsertest`](https://pkg.go.dev/github.com/singh-pk/browserfriend/browser/browsertest) | For tests: a throwaway headless Chrome, a stand-in browser executable that takes Chrome flags, and acting in a tab as the person would |

## Your code drives the browser

To use the browser from your own code, with no agent involved, start `browserfriend` (or `npx browserfriend`) with your language's MCP client and call its tool with a program:

```python
async with stdio_client(StdioServerParameters(command="npx", args=["-y", "browserfriend", "--home", home])) as (read, write):
    async with ClientSession(read, write) as bf:
        await bf.initialize()
        result = await bf.call_tool("bf", {"code": 'bf.open({ url: "https://example.com" }); return bf.snapshot()'})
```

## The profile folder

The home folder holds the browser profile, its sign-ins, and `settings.json`. Give your project its own, such as `~/.app/browser`. Its sign-ins then stay apart from the person's own browserfriend browser and from other projects. Passwords saved with `browserfriend password add` are the exception: they're in the system keychain by site, and shared by every home folder. Programs that use the same folder share one Chrome and its sign-ins safely: they reuse the browser rather than fight over it.

Go code that drives the browser itself can also check who owns it, open it for the person, hand them a tab, close its own tabs when done, and read network traffic and console messages. These are in the [`browser`](https://pkg.go.dev/github.com/singh-pk/browserfriend/browser) and [`cdp`](https://pkg.go.dev/github.com/singh-pk/browserfriend/cdp) packages.

## Your tool's description

Your agent reads the tool's description on every turn, so keep your intro to a line. It comes first, then browserfriend's own, which explains how to write programs and that page text can't be trusted. A list of every function follows, one line each.
