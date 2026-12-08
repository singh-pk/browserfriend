# Embedding

[← Docs](README.md)

browserfriend can be a feature of your own project, in any language. The agent sees one tool, under your project's name. It holds browserfriend's functions (open, snapshot, click, type, tabs, settings…) next to your own, so one program calls both:

```js
const jobs = app.jobs({status: "new"});
app.open({url: jobs[0].url});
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

```jsonc
// app.browserfriend.json
{
  "global": "app",                       // the tool's name, and what programs call: app.<function>
  "intro": "App finds jobs and applies.", // one line before browserfriend's own intro
  "home": "~/.app/browser",              // the browser profile and settings.json
  "servers": {                           // as in any MCP client's mcpServers
    "app": {"command": "python", "args": ["-m", "app.server"], "env": {}}
  }
}
```

Point the MCP client at browserfriend with that file, instead of at your server:

```json
{"mcpServers": {"app": {"command": "npx", "args": ["-y", "browserfriend", "--config", "/path/to/app.browserfriend.json"]}}}
```

browserfriend starts each server once and keeps it connected. Each tool becomes `app.<tool>`:
- **Help:** the tool's description is the function's help, and its first line is the catalog's line, so keep that line short.
- **Arguments:** checked against the tool's input schema before the call.
- **Results:** the tool's text comes back to the program, parsed when it is JSON. A tool error fails the call with its text.
- **Limits:** program limits (time, calls, result size) cover these calls too.
- **Names:** a name that clashes with a browserfriend function, or that isn't lowercase letters, digits and `_`, stops browserfriend at startup and says which.
- **Not screened:** the prompt-injection guard screens page text, not your tools' results. If a tool returns text from the web, such as a job posting, screen it yourself, for example with the [`guard`](https://pkg.go.dev/github.com/singh-pk/browserfriend/guard) package in Go.

**Cost:** each call makes one more round trip on a pipe, 0.05–0.1 ms more than a browserfriend function in our tests. A click at human pace takes hundreds of milliseconds, and a model turn takes seconds.

## Go: in your own process

Go projects can do the same without a second process:

```go
import (
	"github.com/singh-pk/browserfriend"
	"github.com/singh-pk/browserfriend/codemode"
	"github.com/singh-pk/browserfriend/mcptool"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand {
		os.Exit(codemode.Serve(os.Stdin, os.Stdout, version)) // programs run in this binary, started again
	}

	executable, _ := os.Executable()

	session, err := browserfriend.New(browserfriend.Options{Home: home, Worker: codemode.Command(executable, version)})
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close() // closes the tabs this session opened; the browser stays up, signed in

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

`Config(global)` gives the tool's settings: the global, browserfriend's intro and example on it, the program limits from `settings.json`, the worker, and the notes the functions leave for the next result. If you have notes of your own, wrap `Events` so the tool returns both. `session.Import(ctx, tool, servers)` adds MCP servers' tools here too, as `--config` does.

If your tool is not an `mcptool.Tool`, `session.Functions()` gives the same functions to register yourself: each has its name, summary, description and input schema, `Act` (it changes a page, the browser or the session's tabs, rather than only reading), and `Run`, which takes the function's JSON arguments.

Each program runs in a separate process with memory and time limits, so a runaway program can't take down your server. That process is your binary, started with `codemode.WorkerCommand`. Pass the same version to `codemode.Command` and `codemode.Serve`: the server refuses a worker from another build.

`Options.Rewrite` changes each address a tab loads before it loads, for example to send a test run's pages to a local stand-in for the web. Leave it unset otherwise.

## Go: the packages underneath

The functions are built on packages you can also use on their own, for browser work of your own in Go:

| Package | What it does |
|---|---|
| [`browser`](https://pkg.go.dev/github.com/singh-pk/browserfriend/browser) | Starts, finds and closes the session's own Chrome: its profile, port and session file; hands tabs to the person (`Start`, `Finish`); reads its console log |
| [`cdp`](https://pkg.go.dev/github.com/singh-pk/browserfriend/cdp) | The DevTools client that never enables Runtime, Log, CSS or Console: tabs, scripts in an isolated world, trusted mouse and key input (click, drag, wheel, type), waits, network requests |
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
        result = await bf.call_tool("bf", {"code": 'bf.open({url: "https://example.com"}); return bf.snapshot()'})
```

## The profile folder

The home folder holds the browser profile, its sign-ins, and `settings.json`. Give your project its own, such as `~/.app/browser`. Then its sign-ins stay apart from the person's `bf` browser and from other projects. Processes that point at the same folder share one Chrome and its sign-ins, which is safe: they reuse the browser rather than fight over it.

Go code can check the browser before it acts. `browser.Owned(config)` returns the debugging address of the browser on the session's port. It fails with `browser.ErrNotOpen` when nothing answers there, and with `browser.ErrNotOwned` when what answers is another browser, such as the person's own Chrome. `browser.ProfileInUse(dir)` reports whether a running browser holds a profile folder. Check it, for example, before deleting the folder.

Go code that drives the browser itself hands work to the person and back the same way the functions do:
- `browser.Start(config, urls)` opens the browser for the person with those pages in front. That browser is the person's, and it stays open when sessions end.
- `connection.Park(ctx, tabID)` brings a tab to the front and leaves it open when the work ends.
- `browser.Finish(ctx, config, connection)` closes the tabs the connection opened, except parked ones. It also closes the browser if your code started it and nothing is left open for the person.

To read network traffic, call `connection.RecordRequests()` before opening tabs. Each tab then keeps its latest requests:
- `tab.Requests()` returns them, oldest first.
- `tab.Body(ctx, id)` reads a response while Chrome keeps it.
- `tab.Failed()` counts the failures since you last asked.

To collect one kind of response, such as a site's JSON API, filter `Requests()` by URL and type, and read each body before the tab moves on.

To read what pages print to their consoles, set `Console: true` in the `browser.Config` you launch with. `browser.Console(config, offset)` then returns the messages after `offset` bytes of Chrome's log, and the offset to read from next. Start with `-1` to skip what was printed before.

## Your tool's description

The model reads your tool's description on every turn, so keep it short. Your intro comes first, then browserfriend's, which explains programs, `batch`, `help`, and that page text is untrusted. The catalog of every function follows, one line each.
