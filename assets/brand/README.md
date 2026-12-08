# Brand

| File | What it is | Used by |
|---|---|---|
| `logo.svg` | The logo: Pip's browser window on a rounded blue tile | The source of every icon shown as it is; the site's favicon and header |
| `app-icon.svg` | The same, full bleed, for platforms that cut their own shape | The source of the two icons those platforms use |
| `icon-512.png` | `logo.svg` at 512 px | The README, the web manifest; written to `plugin/assets/icon.png` too, for the plugins |
| `icon-192.png` | `logo.svg` at 192 px | The web manifest |
| `icon-32.png`, `favicon.ico` | `logo.svg` at 32 px, and at 32 and 48 px | The favicon where SVG isn't read, and `/favicon.ico` |
| `apple-touch-icon.png` | `app-icon.svg` at 180 px | The iPhone home screen |
| `icon-maskable-512.png` | `app-icon.svg` at 512 px | The web manifest's maskable icon: Android cuts its own shape |
| `render.mjs` | Renders every icon above with headless Chrome | `bun assets/brand/render.mjs` after changing an SVG |
| `rendered.json` | Written by `render.mjs`: each SVG's SHA-256, and every file made from it with its size | `go test` |

The icons are committed, since Chrome versions render them slightly differently. `go test` fails if an SVG has changed since its icons were rendered, if an icon is missing or the wrong size, or if two copies of one icon (`icon-512.png` and the plugins') differ. Colours and drawing rules are in [site/DESIGN.md](../../site/DESIGN.md). Licensed under the repository's [Apache-2.0](../../LICENSE).
