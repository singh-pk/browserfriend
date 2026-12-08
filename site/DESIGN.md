# Design

The site shares its approach with its siblings, Interview Magnet and Snowfence: one character carries the story, outlines are drawn in one ink, colour means something, and the page reads like a calm explanation, not an advert. The colours and the character are browserfriend's own.

## Colour

| Token | Value | Means |
|---|---|---|
| `--ink` | `#0d1230` | Text, the italic serif words, and every outline |
| `--ink2`, `--ink3` | `#464b63`, `#63687f` | Secondary and quiet text |
| `--bg`, `--surface`, `--well` | `#fffcf7`, `#ffffff`, `#f7f4ed` | Cream paper, white cards, insets |
| `--accent` | `#2338b8` (ultramarine) | The agent acting: the main button, ticks, bars, Pip's scarf |
| `--accent-2` | `#1c2d94` | Ultramarine text: links, browserfriend's own column |
| `--accent-edge` | `#18268c` | The 4 px lip under an ultramarine button and the logo tile's edge: blue, never black |
| `--you` | `#c2416b` (berry) | Only where the person is needed: "your turn", important callouts |
| `--scene` | `#e5e8f7` | The faded ultramarine behind drawings |
| `--line`, `--line2` | ink at 10% and 17% | Dividers inside a card; the edge of a card or control |

How colour is used, as on Interview Magnet:

- Ink and cream carry the page. Contrast comes from near-black ink on light cream, not from colour.
- The accent is deep and used in small doses. The italic words in headlines are ink, not accent.
- Hovers go to the paper well with an ink edge, never to a tinted fill. Only the main button changes colour.
- Drawings sit on the faded accent; step 5 ("your turn") on faded berry.

Buttons: the main one is ultramarine with no outline, a 4 px `--accent-edge` lip, a faint top highlight and a soft ultramarine shadow. The white one has the same shape, its outline and lip in ink at about 30%. Both rise on hover and sink when pressed.

Light theme only. Text meets WCAG AA; `npm run check` runs axe on every page.

## Shape and space

Every size comes from a short scale, so edges line up across the page.

- Corners: drawings `--r-art` 24 px, cards `--r-card` 18 px, code and small boxes `--r-box` 12 px, pills and buttons fully round.
- Edges: a card is white with a 1 px `--line2` hairline; only buttons and drawings get the heavier ink edge.
- Width: every page, docs included, is 1180 px with 20 px sides, 32 px from 700 px up (`.wrap`, `--gutter`), as on Interview Magnet, so the nav never moves between pages.
- Height: the nav is 72 px (60 px on phones). Everything in it, the link pill, search, GitHub and Install, is one control height, `--ctl` 40 px (38 px on phones), and each is a white pill or circle with the same hairline.
- Section heads are centred: headline, then one line of lede, then the content.

## Motion

Motion is small and confirms something; it never decorates by itself.

- `--t1` 120 ms for presses, `--t2` 200 ms for hovers, `--t3` 600 ms for reveals, all on one ease-out curve.
- Sections below the fold fade up once as they scroll in, cards in a row a beat apart. Bars in the benchmark grow when they appear.
- The hero drawing idles: the cursor trail marches, the caret blinks, Pip bobs and blinks, the flag waves.
- `prefers-reduced-motion: reduce` turns all of it off; content is then shown at rest.

## Type

Geist for text and headings; Geist Mono for code; Source Serif 4 italic for the few words in a headline that carry the feeling ("like a person."), always in `--accent-2`. Headlines are tight (`letter-spacing: -0.04em`); body text is 17 px at 1.6.

## Pip

Pip is browserfriend: a white mouse whose tail is the cable to your agent, ending in a plug. Pip wears an ultramarine scarf and has pink ears and a berry nose.

- Outlines are `--ink` at 1.5–2.2 px, round caps and joins; fills are flat; no gradients on Pip.
- Pip does what browserfriend does, never more: reads, clicks, types, waits, and stops to raise the berry "your turn" flag at a captcha.
- Every scene is inside a browser window, drawn as a white rectangle with three dots and an address bar on the wash.
- Drawings are SVG with plain attributes, `aria-hidden` when the text beside them says the same thing. Parts that move carry a class (`pip`, `eyes`, `flag`, `caret`, `trail`) and the motion lives in CSS, so the drawing still reads with it off.

## Speed

Speculation rules prefetch the docs as soon as the page is idle and prerender a page when the pointer rests on its link; browsers without them prefetch on hover or focus instead. Fonts are subset and preloaded, the serif only on pages that show it.

## Code

Shiki with the site's own light theme (in `astro.config.mjs`): ultramarine for the language's own words, deep berry for strings, grey italic for comments, bold ink for functions.
