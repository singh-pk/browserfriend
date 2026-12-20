# Design

The site shares its approach with its siblings, Interview Magnet and Snowfence: one character carries the story, outlines are drawn in one ink, colour means something, and the page reads like a calm explanation, not an advert. The colours and the character are browserfriend's own.

## Colour

Every colour is a token, written once in `src/styles/tokens.css`. Other stylesheets use only the tokens (`bun run check` fails on a raw colour anywhere else), and `src/lib/tokens.mjs` reads them for what CSS can't reach: the link-preview cards, the code colours and the web manifest.

| Token                         | Value                           | Means                                                            |
| ----------------------------- | ------------------------------- | ---------------------------------------------------------------- |
| `--ink`                       | `#0d1230`                       | Text, the italic serif words, and every outline                  |
| `--ink2`, `--ink3`            | `#464b63`, `#63687f`            | Secondary and quiet text                                         |
| `--bg`, `--surface`, `--well` | `#fffcf7`, `#ffffff`, `#f7f4ed` | Cream paper, white cards, insets                                 |
| `--accent`                    | `#2b59ff` (bright blue)         | The agent acting: the main button, ticks, bars, Pip's scarf      |
| `--accent-2`                  | `#1d3fd6`                       | Blue text: links, browserfriend's own column                     |
| `--you`                       | `#c2416b` (berry)               | Only where the person is needed: "your turn", important callouts |
| `--scene`                     | `#e2e9ff`                       | The faded blue behind drawings                                   |
| `--line`, `--line2`           | ink at 10% and 17%              | Dividers inside a card; the edge of a card or control            |

How colour is used, as on Interview Magnet:

- Ink and cream carry the page. Contrast comes from near-black ink on light cream, not from colour.
- The accent is deep and used in small doses. The italic words in headlines are ink, not accent.
- Hovers go to the paper well with an ink edge, never to a tinted fill. Only the main button changes colour.
- A card that links somewhere (the docs overview, Previous and Next) stays still and white under the pointer: its hairline darkens to `--line3`, a soft `--lift` shadow raises it, and the overview's cards show a grey arrow after the title. No cobalt edge, no hard ink shadow, no movement: those belong to buttons.
- List bullets in the docs are `--ink3` grey, not cobalt.
- Docs diagrams are a white card with a hairline, like the other cards. Boxes have `--line3` hairlines, browserfriend is the one box in `--accent-soft`, and arrows are `--ink3`, except the path back to the agent, which is cobalt. Numbered badges on the arrows match the numbered steps under the diagram. Colours come from classes in `prose.css`, never from the SVG, and a diagram has a `.tall` drawing for phones.
- Drawings sit on the faded accent; step 5 ("your turn") on faded berry.

Buttons are stickers: 12 px corners, a 2 px ink outline and a hard 4 px ink shadow down and to the right (3 px for the small nav button). They rise toward the pointer on hover and press flat when clicked. The main one is blue, the other white.

Light theme only. Text meets WCAG AA; `bun run check` runs axe on every page.

## Shape and space

Every size comes from a short scale, so edges line up across the page.

- Corners: drawings `--r-art` 24 px, cards `--r-card` 18 px, code and small boxes `--r-box` 12 px, pills and buttons fully round.
- Edges: a card is white with a 1 px `--line2` hairline; only buttons and drawings get the heavier ink edge.
- Width: every page, docs included, is 1180 px with 20 px sides, 32 px from 700 px up (`.wrap`, `--gutter`), as on Interview Magnet, so the nav never moves between pages.
- Height: the nav is 72 px (56 px on phones). Everything in it, the link pill, search, GitHub and Install, is one control height, `--ctl` 40 px (34 px on phones, where GitHub moves to the footer), and each is a white pill or circle with the same hairline.
- Phones (up to 520 px): the home page switches to Interview Magnet's phone scale. Body 15 px, lede 15.5, card titles 17.5, section titles 28, headline 36. 18 px inside cards, 14 px between them, 56 px between sections. The hero keeps only the agent's window, with no frame around it, and the comparison table fits the screen with bf as its first heading (up to 640 px).
- Section heads are centred: headline, then one line of lede, then the content.
- Docs: the sidebar and "On this page" stick at the height they start at, so they never slide. Sections are separated by space, not rules; one line sets the page's title and lede off from the body. Code sits in a small window whose bar names the language and holds Copy. The overview shows each page as a card with an icon drawn like the homepage's. On phones the docs use the home page's phone scale.
- Units: type in rem and breakpoints in em, so a reader's larger default font enlarges the text and moves the breakpoints with it. A box holding text takes `min-height`, never `height`, so bigger text grows the box instead of spilling out. Pixels are for borders, shadows, icons and drawings. Full-screen heights use `dvh` with a `vh` fallback.

## Motion

Motion is small and confirms something; it never decorates by itself.

- `--t1` 120 ms for presses, `--t2` 200 ms for hovers, `--t3` 600 ms for reveals, all on one ease-out curve.
- Sections below the fold fade up once as they scroll in, cards in a row a beat apart. Bars in the benchmark grow when they appear.
- The hero (HeroRun.astro) plays one job once, then holds: the steps arrive in turn, the address is typed key by key, the cursor curves to Continue, the two cards drop in. After that only the caret, the trail and Pip move. With reduced motion it starts finished.
- `prefers-reduced-motion: reduce` turns all of it off; content is then shown at rest.

## Type

Geist for text and headings; Geist Mono for code; Source Serif 4 italic for the few words in a headline that carry the feeling ("like a person."), always in `--ink`. Headlines are tight (`letter-spacing: -0.045em` on the hero, section titles and closing; `-0.04em` on small screens and the 404); body text is 17 px at 1.6.

## Pip

Pip is the mouse's name in these notes and the code only. Visitors never see it: the words on the site name browserfriend, bf in the story where space is short, or "it", so there is one name to learn. Never gloss a short form in brackets, such as "(bf for short)".

Pip is browserfriend: a white mouse whose tail is the cable to your agent, ending in a plug. Pip wears a blue scarf and has pink ears and a berry nose.

- Outlines are `--ink` at 1.5–2.2 px, round caps and joins; fills are flat; no gradients on Pip.
- Pip does what browserfriend does, never more: reads, clicks, types, waits, and stops to raise the berry "your turn" flag at a captcha.
- Every scene is inside a browser window, drawn as a white rectangle with three dots and an address bar on the wash.
- Drawings are SVG with plain attributes, `aria-hidden` when the text beside them says the same thing. Parts that move carry a class (`pip`, `eyes`, `flag`, `caret`, `trail`) and the motion lives in CSS, so the drawing still reads with it off.

## Speed

Speculation rules prefetch the docs as soon as the page is idle and prerender a page when the pointer rests on its link; browsers without them prefetch on hover or focus instead. Fonts are subset and preloaded, the serif only on pages that show it.

## Code

Shiki with the site's own light theme (in `astro.config.mjs`): blue for the language's own words, deep berry for strings, grey italic for comments, bold ink for functions.
