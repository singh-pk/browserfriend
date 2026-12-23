# Commands and files

[← Docs](README.md)

Every browserfriend command and flag, the files it keeps, and the config file for your own project.

- [Commands](#commands)
- [Flags](#flags)
- [App names](#app-names)
- [The home folder](#the-home-folder)
- [A project's config file](#a-projects-config-file)
- [Environment variables](#environment-variables)
- [Exit status](#exit-status)

## Commands

If you installed with npm or a plugin, put `npx` in front, as in `npx browserfriend doctor`. If you installed with Go, run `browserfriend` as it is.

| Command | What it does |
|---|---|
| `browserfriend` | Serves the MCP tool on standard input and output. Your AI app runs this, not you. |
| `browserfriend setup [app...]` | Adds browserfriend to the AI apps it finds, or to the [apps you name](#app-names). [Install](install.md#set-up-every-app-at-once) has more. |
| `browserfriend doctor` | Checks the browser, your settings and your AI apps, and says what to fix. |
| `browserfriend start [url...]` | Opens the browser for you, such as to [sign in](usage.md#signing-in). It stays open. |
| `browserfriend stop` | Ends the background session of `run`, and closes the browser browserfriend started. |
| `browserfriend run <file>` | Runs a program as your agent would and prints its result. [Running from a shell](shell.md) has more. |
| `browserfriend password add <site>` | Saves a sign-in in your computer's keychain for your agent to type unseen. |
| `browserfriend password list` | Lists the sites you saved a sign-in for. |
| `browserfriend password remove <site>` | Removes a saved sign-in. |
| `browserfriend skill` | Prints the guide for an agent that uses browserfriend from a shell. |
| `browserfriend skill install [app...]` | Adds the skill that points shell-only agents to that guide. [Install](install.md#as-a-skill-for-agents-with-only-a-shell) has more. |
| `browserfriend version` | Prints the version. |
| `browserfriend help` | Prints the list of commands and flags. |

## Flags

A flag can go before or after the command's other words, so `run --once program.js` and `run program.js --once` are the same.

| Flag | Works with | What it does |
|---|---|---|
| `--home <folder>` | Every command | Uses this folder for the browser profile and `settings.json`, instead of `~/.browserfriend`. |
| `--config <file>` | Every command | Uses [a project's tool](#a-projects-config-file), with its functions and home folder, instead of the plain `bf` tool. |
| `-e <code>` | `run` | Runs this code instead of a file. |
| `--once` | `run` | Runs the program in a session of its own that ends with it and closes its tabs. |
| `--dry-run` | `setup`, `skill install` | Shows what would change, and changes nothing. |
| `--version` | `browserfriend` | Prints the version. |

`run -` reads the program from standard input, as in `cat program.js | browserfriend run -`.

## App names

`setup` takes these names.

| Name | App | What it gets |
|---|---|---|
| `claude-code` | Claude Code | The plugin |
| `codex` | Codex | The plugin |
| `cursor` | Cursor | An MCP server entry |
| `vscode` | VS Code | An MCP server entry |
| `claude-desktop` | Claude Desktop | An MCP server entry |
| `windsurf` | Windsurf | An MCP server entry |
| `gemini` | Gemini CLI | An MCP server entry |

`skill install` takes `claude-code`, `codex`, `gemini` and `cursor`. It writes the skill to `~/.claude/skills` for Claude Code and to `~/.agents/skills` for the others.

## The home folder

Everything browserfriend keeps is in `~/.browserfriend`, or in the folder you give with `--home`.

| File or folder | What it holds |
|---|---|
| `profile` | The browser profile, with your sign-ins |
| `settings.json` | Your [settings](settings.md) |
| `programs` | Your agent's [saved programs](programs.md#saved-programs) |
| `downloads` | Files your agent [downloads](settings.md#uploads-and-downloads), when you allow it |
| `captures` | [Screenshots and recordings](functions.md#screenshot) your agent made. They stay until you delete them, or ask your agent to with [`captures`](functions.md#captures) |
| `browser-session` | Which browser browserfriend started, so it can reuse or close it |
| `sites.json` | When each site last loaded a page or showed a captcha, so agents running at once share the [per-site waits](settings.md#per-site-pacing) |
| `run-session.json` | The background session of `run`, while it's running |
| `bin` | The program, when a plugin or the npm package downloaded it. This stays in `~/.browserfriend/bin` whatever `--home` says. |

[Saved passwords](usage.md#signing-in) aren't in the folder. They're in your computer's keychain, shared by every home folder.

To keep a project's sign-ins apart from your own, give it a home folder of its own, such as `~/.app/browser`. Programs that use the same folder share one browser and its sign-ins safely, and reuse the browser rather than fight over it.

## A project's config file

A config file turns browserfriend into a tool of your own project, with your functions next to the browser's. [Embedding](embedding.md) shows how to use it.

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

| Field | What it sets |
|---|---|
| `global` | The tool's name, and what programs call, as in `app.open` |
| `intro` | One line your agent reads before browserfriend's own intro |
| `home` | The [home folder](#the-home-folder) for the browser profile and `settings.json` |
| `servers` | The MCP servers whose tools become functions. Each takes `command`, `args` and `env`, as in an MCP client's `mcpServers`. |

It's plain JSON, without comments. A field browserfriend doesn't know, such as `cwd` or `url` in a server, is an error, and so is a typo.

## Environment variables

| Variable | What it does |
|---|---|
| `BF_BIN` | The path of a browserfriend program for the npm package and the plugins to run, such as one you built with Go. Nothing is downloaded then. |
| `BF_CDP_LOG` | When set, prints every message to and from the browser on standard error, for debugging. |

## Exit status

| Status | Means |
|---|---|
| `0` | It worked. |
| `1` | It failed, and standard error says why, such as a program that threw. |
| `2` | A flag or command wasn't understood, and the usage is printed. |
