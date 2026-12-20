# Install

[← Docs](README.md)

Add browserfriend to the AI apps you use, and keep it up to date.

- [Before you start](#before-you-start)
- [Set up every app at once](#set-up-every-app-at-once)
- [Claude Code](#claude-code)
- [Codex](#codex)
- [Any other MCP client](#any-other-mcp-client)
- [As a skill, for agents with only a shell](#as-a-skill-for-agents-with-only-a-shell)
- [With Go](#with-go)
- [Updating](#updating)
- [Where it keeps its files](#where-it-keeps-its-files)
- [How the download is checked](#how-the-download-is-checked)

## Before you start

- An AI app that supports MCP servers, such as Claude Code, Codex, Cursor, VS Code or Claude Desktop.
- Chrome, Edge, Brave or Chromium, on macOS, Linux or Windows.
- [Node](https://nodejs.org) 18 or later, for the plugins and `npx`. To go without Node, install [with Go](#with-go).

## Set up every app at once

The quickest way is to let browserfriend add itself to the AI apps it finds on your computer.

```sh
npx browserfriend setup
```

Claude Code and Codex get the plugin. Cursor, VS Code, Claude Desktop, Windsurf and Gemini CLI get an MCP server entry. Restart your apps afterwards, then run `npx browserfriend doctor` to check that everything is in place.

An app that already has browserfriend is left as it is. Before `setup` changes an app's settings file, it saves a copy with `.before-browserfriend` added to the name.

```sh
npx browserfriend setup cursor vscode   # only these apps
npx browserfriend setup --dry-run       # show the changes, make none
```

The names `setup` takes are `claude-code`, `codex`, `cursor`, `claude-desktop`, `vscode`, `windsurf` and `gemini`.

## Claude Code

To add only the Claude Code plugin, run this in Claude Code.

```sh
/plugin install browserfriend --marketplace singh-pk/browserfriend
```

## Codex

```sh
codex plugin marketplace add singh-pk/browserfriend
codex plugin add browserfriend@browserfriend
```

## Any other MCP client

Cursor, VS Code, Claude Desktop, Windsurf, Cline, Zed and other clients start an MCP server from a command. Add this to the client's MCP settings.

```json
{
  "mcpServers": {
    "browserfriend": {
      "command": "npx",
      "args": ["-y", "browserfriend@latest"]
    }
  }
}
```

Some clients name the key differently, such as `servers` in VS Code. The command and arguments stay the same.

## As a skill, for agents with only a shell

An agent that can run shell commands can use browserfriend without the MCP server, through [`browserfriend run`](shell.md). The browserfriend skill teaches it how.

```sh
npx browserfriend skill install
```

It writes the skill where each agent it finds reads skills, `~/.claude/skills` for Claude Code and `~/.agents/skills` for Codex, Gemini CLI and Cursor. Skill installers find it too, as in `npx skills add singh-pk/browserfriend`.

```sh
npx browserfriend skill install codex       # only this agent
npx browserfriend skill install --dry-run   # show where, write nothing
```

The names it takes are `claude-code`, `codex`, `gemini` and `cursor`.

The skill itself is short. It tells the agent to read `npx browserfriend skill`, the full guide for the version you have. That guide is made from the same function definitions as the MCP tool, so it never falls out of date.

## With Go

If you'd rather not use Node, install browserfriend with Go 1.27.2 or later and add it to your apps.

```sh
go install github.com/singh-pk/browserfriend/cmd/browserfriend@latest
browserfriend setup
```

To add it to one app by hand instead, name the program in that app's MCP settings, or use its own command.

```sh
claude mcp add --scope user browserfriend -- browserfriend
codex mcp add browserfriend -- browserfriend
```

A copy built this way calls itself `dev` in `browserfriend version`. Ready-made downloads for every platform are on the [releases page](https://github.com/singh-pk/browserfriend/releases).

## Updating

With `npx`, there's nothing to do. `browserfriend@latest` picks up each new release when your app starts it. To stay on one release, name it instead, as in `browserfriend@0.2.0`.

For the others, run the commands for the way you installed it.

```sh
# Claude Code
claude plugin marketplace update browserfriend
claude plugin update browserfriend@browserfriend

# Codex
codex plugin marketplace upgrade
codex plugin add browserfriend@browserfriend

# Go
go install github.com/singh-pk/browserfriend/cmd/browserfriend@latest
```

In Claude Code you can also turn on auto-update for the marketplace, under `/plugin` → Marketplaces.

Restart your app after updating. Your sign-ins and settings stay as they are.

## Where it keeps its files

Everything lives in `~/.browserfriend`, with your sign-ins in its `profile` folder and your [settings](settings.md) in `settings.json`. [Saved passwords](usage.md#signing-in) are in your computer's keychain instead. [Commands and files](commands.md#the-home-folder) lists every file, and how to keep them somewhere else with `--home`.

## How the download is checked

npm installs the program for your platform with the package, from a package of its own such as `browserfriend-darwin-arm64` or `browserfriend-linux-amd64`, and checks it against the hash the registry keeps for it.

The plugins have no npm, so they download the program the first time they start. So does the npm package when npm left the platform's package out, as it does with optional dependencies turned off. Each download is checked against a SHA-256 hash that ships with the plugin or package, and a file that doesn't match is never saved or run.

To run a program of your own instead, such as one you built with Go, set the `BF_BIN` environment variable to its path. Nothing is downloaded then.
