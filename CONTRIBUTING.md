# Contributing

Thanks for helping. This page covers the setup, how the code is laid out, how tests are organized, and how a change gets in.

## Setup

You need [mise](https://mise.jdx.dev) and Chrome. mise installs the pinned Go version.

```sh
git clone https://github.com/singh-pk/browserfriend && cd browserfriend
mise install
mise run test      # vet and unit tests
mise run chrome    # tests that drive a real headless Chrome
mise run lint      # go.mod tidy, gofumpt, unused code, staticcheck on every OS: each must print nothing
mise run check     # everything CI runs, plus the race detector
```

To try your build in an MCP client, run `go build ./cmd/browserfriend` and point the client at the binary. With the plugin installed, set `BF_BIN` to your binary instead. `BF_CDP_LOG=1` prints the DevTools protocol traffic to stderr.

## Layout

| Path | What it is |
|---|---|
| `cmd/browserfriend` | the binary: flags, stdio, the code-mode worker subcommand |
| `browser` | finds, launches, reuses and closes the server's own Chrome; `browsertest` starts one for tests |
| `cdp` | the DevTools protocol client: tabs, isolated worlds, trusted input at a person's pace |
| `page` | what the agent reads: the page snapshot (`snapshot.js`), queries, refs |
| `humanize` | timing models for typing, pointer paths and pauses |
| `guard` | finds text aimed at AI agents (prompt injection) in page text |
| `codemode` | runs the agent's JavaScript programs in a separate, limited worker process |
| `mcptool` | the one MCP tool: a catalog of functions, argument checks, results |
| `internal/server` | browserfriend's functions: reading pages (`read.go`), acting on them (`act.go`), settings, and the guard on results (`screen.go`) |
| `internal/proc`, `internal/clock`, `internal/safefile` | process lookup, context-aware sleep, atomic file writes |
| `plugin` | the Claude Code and Codex plugin: manifests and the launcher |
| `docs` | user documentation, linked from the README |
| `bench` | token and task benchmarks against other browser MCP servers ([results](bench/README.md)) |
| `detect` | the bot-detection runner (`mise run detect`), with results in [SECURITY.md](SECURITY.md) |

Packages outside `internal/` are importable by other projects, so keep their exported API small and documented. Their reference docs are built from the doc comments on [pkg.go.dev](https://pkg.go.dev/github.com/singh-pk/browserfriend).

## Code

- Smallest readable code that does the job. No duplication: one way to do each thing.
- New dependencies need a strong reason. Prefer the standard library and the ones already in `go.mod`.
- Every exported name has a doc comment. Comments say why, briefly.
- Errors the agent sees are plain sentences that say what to do next.
- Format with [gofumpt](https://github.com/mvdan/gofumpt). `mise run lint` must print nothing: it checks formatting, unused code, and staticcheck for macOS, Linux and Windows.

## Tests

- **One test file per source file:** `foo.go` is tested in `foo_test.go`. Shared fakes and setup live in `helpers_test.go`.
- **Table-driven** where cases repeat. Use `t.Parallel()` where safe.
- **Tests that need a real Chrome** call `browsertest.Require(t)`. They run only with `BF_CDP_TEST=1` (`mise run chrome`), and on Linux in CI.
- **Golden files** live in `testdata/`. Update them with `go test ./<pkg> -update`, then read the diff before committing.
- **A bug fix comes with a test** that fails without it.

The benchmark (`go run ./bench/agent`) and the detection run (`mise run detect`) call real models and real websites. Run them when a change could affect tokens or detection, and include the numbers in your pull request.

## Pull requests

1. Open an issue first for anything bigger than a fix, so we can agree on the approach.
2. Keep a pull request to one change, with tests, and `mise run check` passing.
3. Describe what changed and why, and how you verified it.

## Releases

Maintainers run the `release` workflow with a version (`gh workflow run release.yml -f version=0.2.0`). It runs the tests and builds every platform. It then pins the binaries' SHA-256 hashes into `plugin/release.json`, bumps the plugin and npm versions, tags, publishes the release, and publishes the npm package (through npm trusted publishing, so no token is stored). Plugin users get it on their next update, npx users on their next start.

## Conduct

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).
