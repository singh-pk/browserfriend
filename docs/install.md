# Install

[← Docs](README.md)

browserfriend works with any app that supports MCP servers. It runs on macOS, Linux and Windows, and drives a Chromium browser you already have: Chrome, Edge, Brave or Chromium. The plugins and the npm package also need [Node](https://nodejs.org) 18 or later.

- [Claude Code](#claude-code)
- [Codex](#codex)
- [Any other MCP client (npx)](#any-other-mcp-client-npx)
- [Let it set itself up](#let-it-set-itself-up)
- [As a skill, for agents with only a shell](#as-a-skill-for-agents-with-only-a-shell)
- [With Go](#with-go)
- [Updating](#updating)
- [Where it keeps its files](#where-it-keeps-its-files)

## Claude Code

```sh
/plugin install browserfriend --marketplace singh-pk/browserfriend
```

## Codex

```sh
codex plugin marketplace add singh-pk/browserfriend
codex plugin add browserfriend@browserfriend
```

## Any other MCP client (npx)

Cursor, VS Code, Claude Desktop, Windsurf, Cline, Zed and other clients start an MCP server from a command. Add this to the client's MCP settings:

```json
{
  "mcpServers": {
    "browserfriend": { "command": "npx", "args": ["-y", "browserfriend@latest"] }
  }
}
```

Some clients name the key differently, such as `servers` in VS Code. The command and arguments stay the same.

## Let it set itself up

Rather than edit settings by hand, let browserfriend add itself to the MCP clients it finds on your computer:

```sh
npx browserfriend setup
```

It installs the plugin in Claude Code and Codex, and adds the entry above to Cursor, VS Code, Claude Desktop, Windsurf and Gemini CLI. A client that already has browserfriend is left as it is, and a settings file it changes is first copied to the same name with `.before-browserfriend` added. To set up only some clients, name them, as in `npx browserfriend setup cursor vscode`: the names are `claude-code`, `codex`, `cursor`, `claude-desktop`, `vscode`, `windsurf` and `gemini`. Add `--dry-run` to see what it would do without changing anything. Restart the clients afterwards.

If something doesn't work, `npx browserfriend doctor` checks the browser, your settings and each client, and says what to fix.

## As a skill, for agents with only a shell

An agent that can run shell commands can use browserfriend without the MCP server, through [`browserfriend run`](usage.md#from-a-shell). To teach it how, add the browserfriend skill:

```sh
npx browserfriend skill install
```

It writes the skill where the agents it finds read skills: `~/.claude/skills` for Claude Code, and `~/.agents/skills` for Codex, Gemini CLI and Cursor. To pick them, name them, as in `npx browserfriend skill install codex` (`claude-code`, `codex`, `gemini` or `cursor`), and add `--dry-run` to see where it would write. The skill is short: it tells the agent to read `npx browserfriend skill`, the full guide for the version you have, generated from the same function definitions as the MCP tool, so it never falls out of date. Skill installers find it too, as in `npx skills add singh-pk/browserfriend`.

## With Go

If you'd rather not use Node, install it with Go 1.27.2 or later and add it to your client:

```sh
go install github.com/singh-pk/browserfriend/cmd/browserfriend@latest
browserfriend setup
```

`setup` adds the program you just installed to your clients. To add it to one client by hand instead, use `claude mcp add --scope user browserfriend -- browserfriend` or `codex mcp add browserfriend -- browserfriend`.

A copy built this way calls itself `dev` in `browserfriend version`. Ready-made downloads for every platform are on the [releases page](https://github.com/singh-pk/browserfriend/releases).

## Updating

| Installed with | To update |
|---|---|
| Claude Code | `claude plugin marketplace update browserfriend && claude plugin update browserfriend@browserfriend`, or turn on auto-update for the marketplace under `/plugin` → Marketplaces |
| Codex | `codex plugin marketplace upgrade && codex plugin add browserfriend@browserfriend` |
| npx | Nothing to do: `browserfriend@latest` picks up each new release when your client starts it. To stay on one release, name it instead, as in `browserfriend@0.2.0`. |
| Go | Run `go install …@latest` again |

Restart your client after updating. Your sign-ins and settings stay as they are.

## Where it keeps its files

Everything lives in `~/.browserfriend`: the browser profile with your sign-ins, your [settings](settings.md), your agent's [saved programs](usage.md#saved-programs) in `programs`, files it [downloads](settings.md#uploads-and-downloads) in `downloads`, and the program itself. [Saved passwords](usage.md#signing-in) are kept in your computer's keychain instead. To keep the profile and settings somewhere else, start browserfriend with `--home` and a folder, as in `"args": ["-y", "browserfriend@latest", "--home", "/path/to/folder"]`. A program the plugins downloaded stays in `~/.browserfriend/bin` either way.

npm installs the program for your platform along with the package, from a package of its own (`browserfriend-darwin-arm64`, `browserfriend-linux-amd64` and so on), and checks it against the hash the registry keeps for it. The plugins have no npm, so they download the program the first time they start; so does the npm package if npm left the platform's package out, as it does with optional dependencies turned off. Each download is checked against a SHA-256 hash that ships with the plugin or package, and a file that doesn't match is never saved or run.

To have the plugins or the npm package run a program of your own instead, such as one you built with Go, set the `BF_BIN` environment variable to its path. Nothing is downloaded then.
