# Contributing

Thanks for helping make browserfriend better. All contributions are welcome: bug reports, ideas, docs and code.

- [Ways to help](#ways-to-help)
- [Setup](#setup)
- [Project layout](#project-layout)
- [Writing code](#writing-code)
- [Writing tests](#writing-tests)
- [Pull requests](#pull-requests)
- [The website](#the-website)
- [One place for each fact](#one-place-for-each-fact)
- [Releases](#releases)
- [Repository settings](#repository-settings)

## Ways to help

| To… | Do this |
|---|---|
| 🐛 **Report a bug** | [Open a bug report](https://github.com/singh-pk/browserfriend/issues/new?template=bug_report.yml) with the steps to reproduce it |
| 💡 **Suggest a feature** | [Open a feature request](https://github.com/singh-pk/browserfriend/issues/new?template=feature_request.yml) that says what you're trying to do |
| 📖 **Improve the docs** | Edit any page in [`docs/`](docs/README.md); the website shows the same files. Small fixes need no issue first |
| 🧑‍💻 **Write code** | Pick an issue, or open one to agree on the approach first |
| 🔒 **Report a security problem** | Privately, as [SECURITY.md](SECURITY.md#reporting-a-vulnerability) describes, not in an issue |

## Setup

You need [mise](https://mise.jdx.dev), which installs the pinned Go, Node and Bun versions, and Chrome. Bun installs and runs the website's tools; Node is what the plugins and the npm package run on, so the tests run the launcher with it.

```sh
git clone https://github.com/singh-pk/browserfriend && cd browserfriend
mise install
```

| Command | What it does |
|---|---|
| `mise run test` | Vet and unit tests |
| `mise run chrome` | Tests that drive a real headless Chrome |
| `mise run lint` | go.mod tidy, `package.json`'s copies, gofumpt, blank lines (wsl), unused code, staticcheck for every OS; must print nothing |
| `mise run check` | The Go checks CI runs (lint and tests), plus the race detector and the real-Chrome tests. The site has its own check |
| `mise run site` | The website at http://localhost:4321, rebuilt as you edit |
| `mise run site-check` | Build the website and check it, as CI does |
| `mise run manifests` | Copy `package.json`'s version, description and addresses into the plugins and GitHub settings |
| `mise run npm-check` | Pack the npm packages for your computer, install them in an empty project, check the binary comes from its platform's package, and print its size and start time, as CI does |
| `mise run access -- -network home` | Opens bot-protected sites in a visible Chrome and records how many it gets through, judged by `claude -p`; add `-set stealthbench -mode agent` for Stealth Bench's 100 sites. Results go to `detect/results/access`, raw evidence to the git-ignored `detect/out` |
| `mise run installs` | Install counts: each release binary's downloads (the plugins download it once per version per computer) and npm's. The installs workflow records them daily in `installs.csv` on the `stats` branch |

**Try your build** in an MCP client: run `go build ./cmd/browserfriend` and point the client at the binary. With the plugin or npm package installed, set `BF_BIN` to your binary instead. `BF_CDP_LOG=1` prints the DevTools protocol traffic to stderr.

## Project layout

| Path | What it is |
|---|---|
| `cmd/browserfriend` | The binary: flags, stdio, the program worker, and the CLI commands (`start`, `stop`, `run` and its background session, `password`, `setup`, `doctor`, `skill`, `version`) |
| `browser` | Finds, starts, reuses and closes the session's own Chrome; opens it for the person (`Start`), ends a session's work in it (`Finish`), reads its console log |
| `cdp` | The DevTools protocol client: tabs, isolated worlds, human-paced input, network requests, dialogs, handing a tab to the person |
| `page` | What the agent reads: the snapshot (`snapshot.js`), queries, refs |
| `humanize` | Timing models for typing and pauses (mouse paths are in `cdp`) |
| `guard` | Finds text aimed at AI agents (prompt injection) |
| `codemode` | Runs the agent's JavaScript programs in a limited worker process |
| `mcptool` | The one MCP tool: its functions, argument checks, results |
| `/` (package `browserfriend`) | browserfriend's functions: reading pages (`read.go`), acting on them (`act.go`), settings, the guard on results (`screen.go`), the session, network, console and capture features (`handoff.go`, `network.go`, `console.go`, `capture.go`), a project's MCP server tools (`import.go`), saved sign-ins (`passwords.go`), sites and per-site pacing (`sites.go`, `pacing.go`), uploads and downloads (`files.go`), saved programs (`programs.go`), giving focus back (`focus*.go`); projects add them to their own tool ([embedding](docs/embedding.md)) |
| `internal/proc`, `clock`, `safefile`, `picture` | Process lookup, sleeping that can be cancelled, atomic file writes, GIFs of recordings |
| `plugin` | The Claude Code and Codex plugins, and the launcher, which is also the npm package's command |
| `docs` | User documentation |
| `bench` | Benchmarks against other browser MCP servers ([results](bench/README.md)) |
| `detect` | The bot-detection run (`mise run detect`), with results in [Bot detection](docs/bot-detection.md), and the real-site run in `detect/access` (`mise run access`) |
| `skills/browserfriend` | The skill for agents with only a shell, built into the binary (`browserfriend skill install`) |
| `site` | The website and its docs, built from the Markdown in this repository ([site/README.md](site/README.md)) |
| `assets/brand` | The logo and app icons, and the script that renders their PNGs |

Packages outside `internal/` can be imported by other projects, so keep their exported API small and documented. Their reference docs are on [pkg.go.dev](https://pkg.go.dev/github.com/singh-pk/browserfriend).

## Writing code

- **Small and readable.** The least code that does the job, with one way to do each thing.
- **Whole words in names.** A name says what the thing is: `timing`, not `tm`; `deadline`, not `dl`; `control`, not `ctl`. Short names are only Go's usual ones: `ctx`, `err`, `ok`, `i` and `j` for loop indexes, `t` and `b` in tests, one- or two-letter method receivers, and `x` and `y` for coordinates. Acronyms such as URL, ID, JSON and CDP are fine.
- **Room to read.** A blank line separates the steps of a function: setting up, each loop or check that does its own job, and the result. Lines inside one step stay together. [wsl](https://github.com/bombsimon/wsl) checks this in `mise run lint`; `wsl -fix ./...` adds the missing lines.
- **Few dependencies.** A new one needs a strong reason; prefer the standard library and what `go.mod` already has.
- **Documented.** Every exported name has a doc comment. Comments say why, briefly.
- **Helpful errors.** Errors the agent sees are plain sentences that say what to do next.
- **Formatted** with [gofumpt](https://github.com/mvdan/gofumpt), and `mise run lint` prints nothing.

## Writing tests

- **One test file per source file:** `foo.go` is tested in `foo_test.go`. Shared fakes and setup go in `helpers_test.go`.
- **Table-driven** where cases repeat, with `t.Parallel()` where it's safe.
- **Real Chrome:** tests that need one call `browsertest.Require(t)`. They run with `BF_CDP_TEST=1` (`mise run chrome`), and on Linux in CI.
- **Golden files** live in `testdata/`. Update them with `go test ./<pkg> -update`, then read the diff before committing.
- **Bug fixes** come with a test that fails without the fix.

If your change could affect token use or bot detection, run the benchmark (`go run ./bench/agent`) or the detection run (`mise run detect`), and put the numbers in your pull request. Both use real models or real websites.

## Pull requests

- [ ] For anything bigger than a fix, an issue where we agreed on the approach
- [ ] One change per pull request, with tests
- [ ] `mise run check` passes
- [ ] `mise run site-check` passes, if the change touches the site, the docs or the README
- [ ] The description says what changed, why, and how you checked it

## The website

[browserfriend.pages.dev](https://browserfriend.pages.dev) is built from this repository's own files: the docs pages are the Markdown in `docs/` and `SECURITY.md`, and the home page reads `README.md`, `detect/results/` and `plugin/release.json`. So a change to the docs or the README changes the site, and `mise run site-check` (also run in CI) tells you if a link, a diagram or a section the home page reads broke. How the site is put together is in [site/README.md](site/README.md).

The site stays out of what users download: the Go module skips `site/` (it has its own `go.mod`), the npm package lists only the launcher and its pinned release, and `plugin/` holds only what a plugin needs. `go test` checks all three.

## One place for each fact

`package.json` is the one place for the version, description, addresses, licence and keywords. `mise run manifests` copies them into both plugins, the marketplace and `.github/repository.json`, and the website reads them from `package.json` itself. The token savings are written in the README's tagline, from the [benchmark](docs/comparison.md); every other place that states them must say the same. `mise run lint` fails if a copy differs, and `go test` if a statement of the savings does.

## Releases

Every change, a release included, lands on `main` through a pull request.

1. On a branch, check that sites still let browserfriend in: `mise run access -- -network home -set stealthbench -reps 2 -mode agent`, from a computer on the network you name. It takes a while and needs `claude` signed in. Compare its pass rate with the last line for that set and mode in `detect/results/access/history.jsonl`; if it dropped, find out why before releasing. Commit the new results with the table it rewrites in [docs/bot-detection.md](docs/bot-detection.md). `-table` rewrites that table alone, from the kept results.
2. Pin the new version: `mise run release-files 0.2.0`. It builds every platform's binary, writes their SHA-256 hashes into `plugin/release.json`, sets the version in `package.json` and its copies, and makes each binary's npm package in `dist/npm`.
3. Open a pull request with those files and merge it.
4. Publish: `gh workflow run release.yml`. It rebuilds the binaries; builds are reproducible, so if any hash differs from what was merged, it stops. Then it tags the release, publishes it on GitHub, and publishes to npm through trusted publishing, so no token is stored: first each binary's package (`browserfriend-darwin-arm64` and the others), then `browserfriend`, which depends on them.

Plugin users get the new version on their next update, and npx users on their next start.

npm lets a workflow publish only a package that already exists, so a new platform package is first published by hand, once: sign in with `npm login` as the package's owner, then run `mise run npm-bootstrap`. It publishes an empty 0.0.0 of each platform package that isn't on npm yet and lets the release workflow publish it from then on.

## Repository settings

The rulesets and repository settings live in `.github/` (`rulesets/*.json`, `repository.json`, `CODEOWNERS`). A maintainer applies them with `mise run github`.

| Rule | Applies to |
|---|---|
| Changes land through a pull request, squash-merged, with lint and the tests on Linux, macOS and Windows passing | Everyone |
| A maintainer (code owner) approves; new commits dismiss earlier approvals; review conversations are resolved | Contributors. Maintainers may merge their own pull requests. |
| No force-pushes, no deletion of `main`; release tags can't be moved or deleted | Everyone |

---

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).
