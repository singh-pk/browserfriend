# Embedding

[← Docs](README.md)

Build browserfriend into your own agent tool, so one program calls its browser functions and yours.

```js
const jobs = app.jobs({ status: "new" });
app.open({ url: jobs[0].url });
return app.snapshot();
```

Your agent sees one tool, under your project's name. The browser functions in it work exactly as in the `bf` tool, with the same human pace, per-site waits, prompt-injection guard and profile.

- [Choose a way in](#choose-a-way-in)
- [Any language, with an MCP server](#any-language-with-an-mcp-server)
- [Go, in your own process](#go-in-your-own-process)
- [Your code drives the browser](#your-code-drives-the-browser)
- [Go packages](#go-packages)
- [Your tool's description](#your-tools-description)

## Choose a way in

| Way | Use it when |
|---|---|
| [Any language, with an MCP server](#any-language-with-an-mcp-server) | Your functions are tools of an MCP server, in any language. browserfriend runs your server and adds its tools. |
| [Go, in your own process](#go-in-your-own-process) | Your project is in Go and you want one program, with no second process. |
| [Your code drives the browser](#your-code-drives-the-browser) | No agent is involved. Your own code sends programs and reads the results. |

Whichever you pick, give your project a [home folder](commands.md#the-home-folder) of its own, such as `~/.app/browser`, so its sign-ins stay apart from your own browserfriend browser.

## Any language, with an MCP server

**1. Write your functions** as ordinary tools of an MCP server, with your language's MCP SDK.

**2. Describe your tool** in a config file, such as `app.json`. [Commands and files](commands.md#a-projects-config-file) explains each field.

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

**3. Point your AI app at browserfriend** with that file, instead of at your server.

```json
{
  "mcpServers": {
    "app": {
      "command": "npx",
      "args": ["-y", "browserfriend", "--config", "/path/to/app.json"]
    }
  }
}
```

Each of your server's tools becomes a function, such as `app.jobs`.

| Part | How it works |
|---|---|
| Help | The tool's description becomes the function's help. Its first line goes in the list of functions, so keep that line short. |
| Arguments | They're checked against the tool's input schema before the call. |
| Results | The tool's text comes back to the program, already parsed if it's JSON. A tool error fails the call with its text. |
| Limits | The [program limits](settings.md#program-limits) on time, calls and result size cover your functions too. |
| Speed | A call takes a fraction of a millisecond more than a browserfriend function. |

A tool's name must start with a lowercase letter and use only lowercase letters, digits and `_`. If a name clashes with a browserfriend function, browserfriend says which when it starts. Don't name a tool `batch` or `help`, because programs would reach the built-in functions instead.

> [!WARNING]
> The prompt-injection guard screens page text, not your functions' results. If a function returns text from the web, such as a job posting, screen it yourself. Go projects can use the [`guard`](https://pkg.go.dev/github.com/singh-pk/browserfriend/guard) package.

## Go, in your own process

Go projects can do the same in one program.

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
	// Programs run in this same binary, started again as a worker.
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand {
		os.Exit(codemode.Serve(os.Stdin, os.Stdout, version))
	}

	// The real file, not a link an update moves.
	executable, _ := os.Executable()
	executable, _ = filepath.EvalSymlinks(executable)

	session, err := browserfriend.New(browserfriend.Options{
		Home:   home,
		Worker: codemode.Command(executable, version),
	})
	if err != nil {
		log.Fatal(err)
	}
	// Closes this session's tabs, and the browser if it started it.
	defer session.Close()

	config := session.Config("app")
	config.Intro = "App finds jobs and applies. " + config.Intro
	tool := mcptool.New(config)
	session.AddTo(tool)                     // app.open, app.snapshot, ...
	mcptool.Add(tool, jobsFunc, handleJobs) // your own functions

	implementation := &mcp.Implementation{Name: "app", Version: version}
	mcpServer := mcp.NewServer(implementation, nil)
	tool.Register(mcpServer)
	mcpServer.Run(ctx, &mcp.StdioTransport{})
}
```

`session.Config` gives the tool browserfriend's intro, the program limits from `settings.json`, and the worker. `session.Import` adds MCP servers' tools, the way `--config` does.

**Programs run in a worker.** Each program runs in a separate process with its own memory and time limits, so a runaway program can't take down your server. That process is your own binary, started again with `codemode.WorkerCommand`. Pass the same version to `codemode.Command` and `codemode.Serve`, because a worker from another build is refused.

**Without `mcptool`.** If your tool isn't an `mcptool.Tool`, `session.Functions()` gives the same functions to register yourself. Each has a name, summary, description and input schema, `Act`, which says whether it changes anything rather than only reading, and `Run`, which takes the function's JSON arguments. `Run` expects arguments already checked against the schema, with defaults filled in, as `mcptool` does.

**Notes and questions.** The notes browserfriend adds to a result, such as a failed request or a page error, come through `session.Config(global).Events`. With [`sites.confirm`](settings.md#sites) set, the questions for the person come through `session.Config(global).Questions`. Ask the person each one and pass their answer to `Answer`, as `mcptool.Yes`, `mcptool.No`, or `mcptool.Unasked` when you can't ask. An `mcptool.Tool` asks through the person's AI app by itself. Pictures for the agent to look at, with [`screenshots`](settings.md#screenshots) set to `show`, come through `session.Config(global).Images` after each program.

### Options

| Option | What it does |
|---|---|
| `Home` | The [home folder](commands.md#the-home-folder) for the profile and `settings.json` |
| `Worker` | The process programs run in, from `codemode.Command` |
| `Rewrite` | Changes each address a tab loads before it loads, such as to send a test run's pages to a local stand-in. Leave it unset otherwise. |
| `Browser` | Gives the browser the session drives, when your program keeps one somewhere other than `<Home>/profile` |

`Browser` is a function that returns a [`browser.Config`](https://pkg.go.dev/github.com/singh-pk/browserfriend/browser#Config) with the profile folder, session file, port, browser program and `SavePort`, which records a new port if the browser has to move. The session calls it each time it needs the browser, so return your current settings, including a port `SavePort` saved, and make it safe to call from any goroutine. `settings.json` still comes from the home folder, but its `browser` part is ignored. Start, open and close that browser with the same config, through `browser.Ensure`, `browser.Start` and `browser.Close`, so only one program manages it.

### Sharing tabs with your code

If your own code also works on the session's tabs over its own DevTools connection, these help.

| Method | What it does |
|---|---|
| `session.TargetID("t1")` | Gives the browser's own id for a tab |
| `session.Release("t1")` | Hands a tab to the person. `finish` and `Close` then leave it open, and the session can still read it. |
| `session.Adopt(ctx, targetID)` | Gives a tab that's already open, such as one handed over before a restart, a short id in the new session. The tab stays the person's. It never starts the browser, and returns an error when none is running. |

In a released or adopted tab, a window the session's own action opens becomes a session tab, while a window the person opens stays theirs.

The full Go API is on [pkg.go.dev](https://pkg.go.dev/github.com/singh-pk/browserfriend).

## Your code drives the browser

To use the browser from your own code with no agent, start `browserfriend` with your language's MCP client and call its tool with a program.

```python
from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client

server = StdioServerParameters(
    command="npx", args=["-y", "browserfriend", "--home", home]
)
program = 'bf.open({ url: "https://example.com" }); return bf.snapshot()'

async with stdio_client(server) as (read, write):
    async with ClientSession(read, write) as bf:
        await bf.initialize()
        result = await bf.call_tool("bf", {"code": program})
```

Each call works like one of your agent's, so the result is what the program returns.

## Go packages

The functions are built on packages you can also use on their own, for browser work of your own in Go.

| Package | What it does |
|---|---|
| [`browser`](https://pkg.go.dev/github.com/singh-pk/browserfriend/browser) | Starts, finds and closes the session's own Chrome, with its profile, port and session file. Opens it for the person, ends a session's work in it, and reads its console log. |
| [`cdp`](https://pkg.go.dev/github.com/singh-pk/browserfriend/cdp) | The DevTools client that never enables Runtime, Log, CSS or Console. Tabs, scripts in an isolated world, trusted mouse and key input, waits, network requests, and handing a tab to the person. |
| [`page`](https://pkg.go.dev/github.com/singh-pk/browserfriend/page) | Acts on elements like a person. Scrolls one into view and clear of overlays, then clicks or drags it. Takes the snapshot, runs DOM queries and puts files on file inputs. |
| [`guard`](https://pkg.go.dev/github.com/singh-pk/browserfriend/guard) | Screens untrusted text for prompt injection and returns a cleaned copy |
| [`humanize`](https://pkg.go.dev/github.com/singh-pk/browserfriend/humanize) | Draws human timing for typing and pauses |
| [`browser/browsertest`](https://pkg.go.dev/github.com/singh-pk/browserfriend/browser/browsertest) | For tests. A throwaway headless Chrome, a stand-in browser program that takes Chrome flags, and acting in a tab as the person would. |

## Your tool's description

Your agent reads the tool's description on every turn, so keep your intro to one line. It comes first, then browserfriend's own, which explains how to write programs and that page text can't be trusted. A list of every function follows, one line each.
