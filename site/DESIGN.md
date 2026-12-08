# Design

The site shares its approach with its siblings, Interview Magnet and Snowfence: one character carries the story, outlines are drawn in one ink, colour means something, and the page reads like a calm explanation, not an advert. The colours and the character are browserfriend's own.

## Colour

| Token | Value | Means |
|---|---|---|
| `--ink` | `#121a33` | Text and every outline |
| `--ink2`, `--ink3` | `#4a5068`, `#6b7088` | Secondary and quiet text |
| `--bg`, `--surface`, `--well` | `#fbfaf7`, `#ffffff`, `#f2f1ec` | Paper, cards, insets |
| `--accent` | `#2f5fe0` (cobalt) | The agent acting: buttons, links, browserfriend's own column |
| `--accent-2` | `#1f43b0` | Cobalt text on light backgrounds (passes AA) |
| `--you` | `#d6457a` (berry) | Only where the person is needed: "your turn", important callouts |
| `--scene`, `--scene2` | `#dfe6fb`, `#ece4f8` | The wash behind drawings |

Light theme only. Text meets WCAG AA; `npm run check` runs axe on every page.

## Type

Geist for text and headings; Geist Mono for code; Source Serif 4 italic for the few words in a headline that carry the feeling ("like a person."), always in `--accent-2`. Headlines are tight (`letter-spacing: -0.04em`); body text is 17 px at 1.6.

## Pip

Pip is browserfriend: a white mouse whose tail is the cable to your agent, ending in a plug. Pip wears a cobalt scarf and has pink ears and a berry nose.

- Outlines are `--ink` at 1.5–2.2 px, round caps and joins; fills are flat; no gradients on Pip.
- Pip does what browserfriend does, never more: reads, clicks, types, waits, and stops to raise the berry "your turn" flag at a captcha.
- Every scene is inside a browser window, drawn as a white rectangle with three dots and an address bar on the wash.
- Drawings are SVG with plain attributes (no CSS), `aria-hidden` when the text beside them says the same thing.

## Code

Shiki with the site's own light theme (in `astro.config.mjs`): cobalt for the language's own words, deep lilac for strings, grey italic for comments, bold ink for functions.
