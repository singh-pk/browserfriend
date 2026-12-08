# Embedding

[← Docs](README.md)

browserfriend can be a feature of your own Go project. Your MCP server keeps one tool, under your own name. It holds browserfriend's functions (open, snapshot, click, type, tabs, settings…) next to your own functions, so one program can call both:

```js
const jobs = app.jobs({status: "new"});
app.open({url: jobs[0].url});
return app.snapshot();
```

The functions behave exactly as they do in the `bf` tool: human pacing, per-site gaps, the prompt-injection guard, and the browser's own profile.

- [Set it up](#set-it-up)
- [The worker](#the-worker)
- [The profile folder](#the-profile-folder)
- [Your tool's description](#your-tools-description)
- [Without Go](#without-go)

## Set it up

```sh
go get github.com/singh-pk/browserfriend
```

```go
import (
	"github.com/singh-pk/browserfriend"
	"github.com/singh-pk/browserfriend/codemode"
	"github.com/singh-pk/browserfriend/mcptool"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == codemode.WorkerCommand {
		os.Exit(codemode.Serve(os.Stdin, os.Stdout, version)) // see "The worker"
	}

	executable, _ := os.Executable()

	session, err := browserfriend.New(browserfriend.Options{Home: home, Worker: codemode.Command(executable, version)})
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close() // closes the tabs this session opened; the browser stays up, signed in

	config := session.Config("app")
	config.Intro = "Your tool's own words. " + config.Intro
	tool := mcptool.New(config)
	session.AddTo(tool)                          // app.open, app.snapshot, app.click, ...
	mcptool.Add(tool, jobsFunc, handleJobs)      // your own functions, in the same tool

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "app", Version: version}, nil)
	tool.Register(mcpServer)
	mcpServer.Run(ctx, &mcp.StdioTransport{})
}
```

`Config(global)` gives the tool's settings: the global the programs call (`app`), browserfriend's intro and example on that global, the program limits from `settings.json`, the worker, and the notes the functions leave for the next result. Change what you need before `mcptool.New`. If you have notes of your own, wrap `Events` so the tool returns both.

## The worker

Each program runs in a separate process with memory and time limits, so a runaway program can't take down your server. That process is your own binary, started with `codemode.WorkerCommand`, and the first lines of `main` above hand it to `codemode.Serve`. Pass the same version string to `codemode.Command` and to `codemode.Serve`: the server refuses a worker from a different build.

## The profile folder

`Options.Home` holds the browser profile, its sign-ins, and `settings.json`. Give your project its own folder, such as `~/.app/browser`. Then its sign-ins stay apart from the person's `bf` browser and from other projects. Two projects that point at the same folder share one Chrome and its sign-ins, which is safe: they reuse the browser rather than fight over it.

## Your tool's description

The model reads your tool's description on every turn, so keep yours short. Put a line about your project first, then browserfriend's intro, which explains programs, `batch`, `help`, and that page text is untrusted. `mcptool` adds the catalog of every function after it.

## Without Go

From any other language, run browserfriend as a separate MCP server next to your own (`npx browserfriend`, see [Install](install.md)). The agent then sees two tools, and a program can't call your functions and the browser's together. Embedding avoids both.
