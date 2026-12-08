# The browserfriend website

[browserfriend.pages.dev](https://browserfriend.pages.dev): the home page and the docs, built with [Astro](https://astro.build) into plain HTML and hosted on Cloudflare Pages.

```sh
mise run site          # http://localhost:4321, rebuilt as you edit
mise run site-check    # build into _site/ and check it, as CI does
```

Search works only on a build (`npm run build`, then `npx astro preview`), since its index is made after the pages.

## Where the words come from

Nothing on the site is a copy. Each page is read from the repository when the site is built, so the site and GitHub always say the same thing:

| On the site                                     | From                                                                                                       |
| ----------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| `/`                                             | `README.md` (tagline, why, use cases, install, comparison), `detect/results/*.json`, `plugin/release.json` |
| `/docs`, `/docs/<page>`                         | `docs/*.md`; `/docs/security` is `SECURITY.md`; `bench/README.md` stays on GitHub                          |
| The sidebar's names and the pages' descriptions | The tables in `docs/README.md`                                                                             |
| `/index.md`, `/docs/<page>.md`                  | The same Markdown, with links made absolute, for agents and "Copy page"                                    |
| `/llms.txt`                                     | The repository's `llms.txt`, linking to those Markdown pages                                               |
| `/results/*.json`                               | `detect/results/`                                                                                          |

Only a few lines are written in `site/`: the home page's headline, the six storyboard captions and the closing line (`src/pages/index.astro`).

The build stops, saying what to fix, if a README section the home page reads is missing or changed shape, if a doc links to a file that doesn't exist, or if a Mermaid diagram changed. A diagram is drawn by hand for the site, in `src/diagrams/<page>.svg`, next to the exact Mermaid source it was drawn from (`<page>.mmd`). Change the Mermaid in the doc, and the build asks you to redraw the picture and copy the new source over.

To add a docs page, add its row to the table in `docs/README.md` and its path to `GROUPS` in `src/lib/repo.mjs`.

## Layout

| Path                              | What it is                                                                                                                        |
| --------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `src/lib/repo.mjs`                | The pages and their addresses, and how a repository link becomes a site link                                                      |
| `src/lib/landing.mjs`             | Reads the home page's words and numbers from the repository                                                                       |
| `src/lib/doc-html.mjs`            | Turns a doc's GitHub Markdown into the site's page: callouts, diagrams, links                                                     |
| `src/content.config.ts`           | Loads the docs                                                                                                                    |
| `src/pages/`                      | The home page, the docs, the Markdown copies, `llms.txt`, `llms-full.txt`, the sitemap, the web manifest, the 404 page            |
| `src/lib/seo.mjs`                 | Each page's search title and description, its link-preview card's words and alt text, and the project's profiles (GitHub, npm, X) |
| `src/layouts/`, `src/components/` | The page shell, the docs layout, the nav, the footer, search                                                                      |
| `src/styles/`                     | `base.css` on every page, `home.css` and `doc.css`                                                                                |
| `src/scripts/site.js`             | The only script: copy buttons, tabs, search, "On this page"                                                                       |
| `src/art/`, `src/diagrams/`       | The drawings of Pip, and the docs' diagrams                                                                                       |
| `src/fonts/`                      | Geist, Geist Mono and Source Serif 4, with their licences                                                                         |
| `public/`                         | `_headers` (security headers, caching) and `robots.txt` (AI crawlers named and allowed)                                           |
| `postbuild.mjs`, `og.mjs`         | After the build: font cutting, Early Hints, results, `security.txt`, the search index, link-preview cards                         |
| `check.mjs`, `seo-audit.mjs`      | The checks CI runs on the built site, and its search and answer-engine audit                                                      |
| `DESIGN.md`                       | The colours, type and drawing rules                                                                                               |

`go.mod` here only keeps `site/` out of the Go module, so `go install` and `go test ./...` never see it.

## Checks

`npm run check` (after `npm run build`) opens every page in Chrome at 320 and 1280 px, with the site's own security headers, and fails on: a console error or failed request, anything wider than the screen, an accessibility problem found by [axe](https://github.com/dequelabs/axe-core), a broken link or `#anchor`, search that finds nothing, and a page over its size budget. It also checks that the npm package ships no site files and that the plugin's icon and the header logo match `assets/brand/`.

It also runs `seo-audit.mjs`, the same search and answer-engine audit as Interview Magnet's, and prints a score for each group; any failed check fails the build:

- **SEO**: titles of 30–65 characters and descriptions of 70–160, unique; canonical addresses; `en-US`; one h1; a complete social card (Open Graph and X) with its own 1200 × 630 picture and alt text that says what it shows; icons and a web manifest; the sitemap, `robots.txt` and a noindex 404.
- **GEO**: `llms.txt` in the llmstxt.org shape; every link in it and in the Markdown copies resolves; every page links its Markdown copy; AI crawlers allowed by name; 600+ words on the home page before any script runs; the token figures and test counts agree between the page, `index.md` and `llms.txt`.
- **AEO**: structured data as one graph (site, page, maker, and the app or article) that matches the page; the feature list matches the visible features; breadcrumbs; the FAQ's structured data has every visible question word for word, and each answer opens with a paragraph under 60 words.

## Publishing

`.github/workflows/site.yml` builds and checks the site on every pull request that touches it, publishes a preview for pull requests from this repository (not from forks, which get no secrets), and publishes `main` to Cloudflare Pages. It needs two secrets in the `site` environment: `CLOUDFLARE_API_TOKEN`, a token with only the "Cloudflare Pages: Edit" permission, and `CLOUDFLARE_ACCOUNT_ID`.

## Privacy

The site counts visits with [Cloudflare Web Analytics](https://www.cloudflare.com/web-analytics/), which sets no cookies and collects no personal data. Its token is in `src/lib/repo.mjs` (`ANALYTICS_TOKEN`); with none, no analytics loads. The site loads nothing else from other servers.

## Licences

The site's code and drawings are under the repository's [Apache-2.0](../LICENSE) licence. The fonts are under the SIL Open Font License 1.1: [Geist and Geist Mono](src/fonts/geist-OFL.txt) by Vercel, [Source Serif 4](src/fonts/source-serif-OFL.md) by Adobe. The site serves Geist cut to the characters it uses; Source Serif 4 and Geist Mono are served unchanged.
