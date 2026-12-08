# Install

[← Docs](README.md)

browserfriend needs a Chromium browser (Chrome, Edge, Brave or Chromium) and runs on macOS, Linux and Windows. The plugins and the npm package also need [Node](https://nodejs.org) 18 or later, which runs a small launcher.

- [Claude Code](#claude-code)
- [Codex](#codex)
- [Any other MCP client (npx)](#any-other-mcp-client-npx)
- [With Go](#with-go)
- [How the download is verified](#how-the-download-is-verified)
- [Updating](#updating)
- [Options](#options)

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

Cursor, VS Code, Claude Desktop, Windsurf, Cline, Zed and other clients take an MCP server as a command. Add this to the client's MCP settings:

```json
{
  "mcpServers": {
    "browserfriend": { "command": "npx", "args": ["-y", "browserfriend@latest"] }
  }
}
```

Some clients name the key differently, such as `servers` in VS Code. The command and arguments stay the same.

## With Go

Without Node, install the binary with Go and register it with your client:

```sh
go install github.com/singh-pk/browserfriend/cmd/browserfriend@latest
claude mcp add browserfriend -- browserfriend   # or: codex mcp add browserfriend -- browserfriend
```

Prebuilt binaries for every platform are also on the [releases page](https://github.com/singh-pk/browserfriend/releases).

## How the download is verified

On first start, the plugin or npm package downloads the binary for your platform from this repository's release. It then checks the binary against the SHA-256 hash pinned in [`plugin/release.json`](../plugin/release.json). If the hashes differ, it won't run or keep the file. The binary is kept in `~/.browserfriend/bin/`.

## Updating

| Installed with | To update |
|---|---|
| Claude Code | `claude plugin marketplace update browserfriend && claude plugin update browserfriend@browserfriend`, or turn on auto-update for the marketplace under `/plugin` → Marketplaces |
| Codex | `codex plugin marketplace upgrade && codex plugin add browserfriend@browserfriend` |
| npx | Nothing: `browserfriend@latest` picks up a new release when the client starts it. To stay on one release, name it instead, as in `browserfriend@0.1.0`. |
| Go | Run `go install …@latest` again |

Restart the client after updating. The new binary is downloaded and checked on the next start, and the old one is removed. Your profile and settings in `~/.browserfriend` stay as they are.

## Options

| Option | What it does |
|---|---|
| `--home DIR` | Keep the profile and settings in `DIR` instead of `~/.browserfriend` |
| `start [url...]` | Open the browser for you, such as to sign in to a site, instead of serving. It stays open when sessions end. |
| `--config FILE` | Serve a project's tool: its name, intro, home, and the MCP servers whose tools it adds ([embedding](embedding.md)) |
| `BF_BIN` | Run this binary instead of downloading one, such as your own build |
| `BF_CDP_LOG=1` | Print the DevTools protocol traffic to stderr, for debugging |
