# The browserfriend website

[browserfriend.pages.dev](https://browserfriend.pages.dev): the home page and the docs, built with [Astro](https://astro.build) into plain HTML and hosted on Cloudflare Pages.

```sh
mise run site          # http://localhost:4321, rebuilt as you edit
mise run site-check    # lint, build into _site/ and check it, as CI does
bun run lint           # oxlint, oxfmt --check and Biome (CSS)
bun run format         # oxfmt, then oxlint --fix
```

Search works only on a build (`bun run build`, then `bun run preview`), since its index is made after the pages.

## Where the words come from

Nothing on the site is a copy. Each page is read from the repository when the site is built, so the site and GitHub always say the same thing:

| On the site                            | From                                                                                                                                                                                               |
| -------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/`                                    | `README.md` (tagline, why, use cases, install, comparison), `docs/comparison.md` (every tool's tokens), `detect/results/*.json`, `detect/results/access/stealthbench*.json`, `plugin/release.json` |
| `/docs`, `/docs/<page>`                | `docs/*.md`; `/docs/security` is `SECURITY.md`; `bench/README.md` stays on GitHub                                                                                                                  |
| The sidebar's names and overview cards | The table in `docs/README.md`                                                                                                                                                                      |
| Search titles and descriptions         | `src/lib/seo.mjs`, falling back to the table in `docs/README.md`                                                                                                                                   |
| `/index.md`, `/docs/<page>.md`         | The same Markdown, with links made absolute, for agents and "Copy page"                                                                                                                            |
| `/llms.txt`                            | The repository's `llms.txt`, linking to those Markdown pages                                                                                                                                       |
| `/llms-full.txt`                       | `README.md` and every docs page's Markdown, in sidebar order                                                                                                                                       |
| `/results/*.json`                      | `detect/results/`                                                                                                                                                                                  |

Only a few lines are written in `site/`. On the home page, all in `src/components/home/`: the home page's headline (`Hero.astro`), the storyboard captions (`Story.astro`), the closing line (`Closing.astro`), each section's title, and short notes beside the README's words, such as the line under the token chart (`Comparison.astro`) and the install link (`Install.astro`). Elsewhere: search titles and descriptions (`src/lib/seo.mjs`), the nav's names (`Nav.astro`), the 404 page (`src/pages/404.astro`) and the app manifest's description (`src/pages/manifest.webmanifest.js`).

The build stops, saying what to fix, if a README section the home page reads is missing or changed shape, if a doc links to a file that doesn't exist, or if a Mermaid diagram changed. A diagram is drawn by hand for the site, in `src/diagrams/<page>.svg`, next to the exact Mermaid source it was drawn from (`<page>.mmd`). Change the Mermaid in the doc, and the build asks you to redraw the picture and copy the new source over.

To add a docs page, add its row to the table in `docs/README.md` and its path to `GROUPS` in `src/lib/docs.mjs`.

## Layout

Pages load the data; components only draw what their props give them, and each imports its own stylesheet.

| Path                                                             | What it is                                                                                                                                                                          |
| ---------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `src/lib/config.mjs`                                             | The site's address, the repository and npm (from `package.json`), the X handles, the analytics token                                                                                |
| `src/lib/repo.mjs`                                               | Reading files from the repository                                                                                                                                                   |
| `src/lib/docs.mjs`                                               | The docs pages, their groups in the sidebar, names and descriptions                                                                                                                 |
| `src/lib/links.mjs`                                              | How a repository link becomes a site link, and the Markdown copy of each page                                                                                                       |
| `src/lib/landing.mjs`                                            | Reads the home page's words and numbers from the repository                                                                                                                         |
| `src/lib/doc-html.mjs`                                           | Turns a doc's GitHub Markdown into the site's page: callouts, diagrams, links                                                                                                       |
| `src/lib/markdown.mjs`                                           | Escaping, inline Markdown and plain text                                                                                                                                            |
| `src/lib/seo.mjs`                                                | Each page's search title and description, and its link-preview card's words and alt text                                                                                            |
| `src/lib/structured-data.mjs`                                    | The JSON-LD graph: the site, the maker and their profiles, the app, each docs page                                                                                                  |
| `src/lib/icons.mjs`                                              | The small drawings beside docs cards and the "Why" tiles                                                                                                                            |
| `src/lib/tokens.mjs`                                             | Reads colours from `tokens.css` for what CSS can't reach: link-preview cards, code colours, the manifest                                                                            |
| `src/content.config.js`                                          | Loads the docs                                                                                                                                                                      |
| `src/pages/`                                                     | The home page, the docs, the Markdown copies, `llms.txt`, `llms-full.txt`, the sitemap, `robots.txt` (AI crawlers named and allowed), the web manifest, `favicon.ico`, the 404 page |
| `src/layouts/`                                                   | The page shell (`Base.astro`) and the docs page (`Doc.astro`)                                                                                                                       |
| `src/components/`                                                | The nav, the footer, search, the logo; `home/` has one component per home-page section                                                                                              |
| `src/styles/tokens.css`                                          | Every colour, radius, font, duration and size; the only stylesheet allowed raw colours                                                                                              |
| `src/styles/*.css`                                               | Shared by every page: `base`, `buttons`, `code`, `motion`; and the 404 page's `not-found`                                                                                           |
| `src/styles/components/`, `docs/`, `home/`                       | One stylesheet per component, docs part or home-page section, named after it                                                                                                        |
| `src/scripts/site.js`                                            | The only script: copy buttons, tabs, search, "On this page"                                                                                                                         |
| `src/art/`, `src/diagrams/`                                      | The drawings of Pip, and the docs' diagrams                                                                                                                                         |
| `src/fonts/`                                                     | Geist, Geist Mono and Source Serif 4, with their licences                                                                                                                           |
| `public/`                                                        | `_headers` (security headers, caching)                                                                                                                                              |
| `postbuild.mjs`, `fonts.mjs`, `og.mjs`                           | After the build: fonts cut to the characters used, Early Hints, results, `security.txt`, the search index, link-preview cards                                                       |
| `check.mjs`, `seo-audit.mjs`                                     | The checks CI runs on the built site, and its search and answer-engine audit                                                                                                        |
| `.oxlintrc.json`, `.oxfmtrc.json`, `biome.json`, `.editorconfig` | Lint and format settings                                                                                                                                                            |
| `DESIGN.md`                                                      | The colours, type and drawing rules                                                                                                                                                 |

`go.mod` here only keeps `site/` out of the Go module, so `go install` and `go test ./...` never see it.

## Checks

`bun run lint` runs [oxlint](https://oxc.rs/docs/guide/usage/linter) on the JavaScript and Astro files (with a blank line between steps, from `@stylistic`), [oxfmt](https://oxc.rs/docs/guide/usage/formatter) to check formatting, and [Biome](https://biomejs.dev) to lint the CSS, which Oxc doesn't cover yet. `bun run format` fixes what can be fixed.

`bun run check` (after `bun run build`) opens every page in Chrome at 320 and 1280 px, with the site's own security headers, and fails on: a console error or failed request, anything wider than the screen, an accessibility problem found by [axe](https://github.com/dequelabs/axe-core), a broken link or `#anchor`, search that finds nothing, and a page over its size budget. It also checks that no stylesheet but `tokens.css` writes a raw colour. What users download, the npm package and the plugins, is checked by the Go tests, so the site's files can't reach it.

It also runs `seo-audit.mjs`, a search and answer-engine audit, and prints a score for each group; any failed check fails the build:

- **SEO**: titles of 30–65 characters and descriptions of 70–160, unique; canonical addresses; `en-US`; one h1; a complete social card (Open Graph and X) with its own 1200 × 630 picture, under 600 KB for WhatsApp, shown large in search (`max-image-preview:large`), and alt text that says what it shows; icons and a web manifest; the sitemap, `robots.txt` and a noindex 404.
- **GEO**: `llms.txt` in the llmstxt.org shape; every link in it and in the Markdown copies resolves; every page links its Markdown copy; AI crawlers allowed by name; 600+ words on the home page before any script runs; the token figures and test counts agree between the page, `index.md` and `llms.txt`.
- **AEO**: structured data as one graph (site, page, maker, and the app or article) that matches the page; the feature list matches the visible features; breadcrumbs; the FAQ's structured data has every visible question word for word, and each answer opens with a paragraph under 60 words.

## Publishing

`.github/workflows/site.yml` builds and checks the site on every pull request that touches it, publishes a preview for pull requests from this repository (not from forks, which get no secrets), and publishes `main` to Cloudflare Pages. It needs two secrets in the `site` environment: `CLOUDFLARE_API_TOKEN`, a token with only the "Cloudflare Pages: Edit" permission, and `CLOUDFLARE_ACCOUNT_ID`.

## Privacy

The site counts visits with [Cloudflare Web Analytics](https://www.cloudflare.com/web-analytics/), which sets no cookies and collects no personal data. Its token is in `src/lib/config.mjs` (`ANALYTICS_TOKEN`); with none, no analytics loads. It counts only visits to the site's own address (not previews or local builds) from browsers not driven by automation or running headless, so tests and audits don't count. The site loads nothing else from other servers.

## Licences

The site's code and drawings are under the repository's [Apache-2.0](../LICENSE) licence. The fonts are under the SIL Open Font License 1.1: [Geist and Geist Mono](src/fonts/geist-OFL.txt) by Vercel, [Source Serif 4](src/fonts/source-serif-OFL.md) by Adobe. The site serves each font cut to the characters it shows. A cut font is a modified version, and Source Serif 4's licence reserves the name "Source", so the site's cut is named Browserfriend Serif; its copyright notice is unchanged.
