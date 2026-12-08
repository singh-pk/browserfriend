# Brand

| File | What it is | Used by |
|---|---|---|
| `logo.svg` | The logo: Pip's browser window on a blue tile | The site's favicon and header |
| `app-icon.svg` | The same, full bleed, for platforms that round the corners themselves | Source of the two PNGs below |
| `icon-512.png` | `logo.svg` at 512 px | The README; copied to `plugin/assets/icon.png` for the plugins |
| `apple-touch-icon.png`, `icon-32.png` | `app-icon.svg` at 180 and 32 px | The site |
| `icon-192.png`, `icon-maskable-512.png` | `app-icon.svg` at 192 and 512 px | The site's web manifest (`/manifest.webmanifest`); the maskable one is full bleed for Android's own shape |
| `render.mjs` | Renders the PNGs with headless Chrome | `node assets/brand/render.mjs` after changing an SVG |

The PNGs are committed, since Chrome versions render them slightly differently. `site/check.mjs` checks that the plugin's icon is `icon-512.png` and that the site's header logo draws `logo.svg`. Colours and drawing rules are in [site/DESIGN.md](../../site/DESIGN.md). Licensed under the repository's [Apache-2.0](../../LICENSE).
