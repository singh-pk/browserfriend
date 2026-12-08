# Social profiles

Images and text for browserfriend's social accounts.

| Account | Address |
| --- | --- |
| X | Not created yet. Once it is, set `X_SITE` in `site/src/lib/seo.mjs` to its handle (without the @): the pages then carry `twitter:site`, the footer links it, and the structured data lists it among the project's profiles. |
| Maker | https://x.com/heypksn (`X_CREATOR`, credited in the footer and as `twitter:creator`) |
| GitHub | https://github.com/singh-pk/browserfriend |
| npm | https://www.npmjs.com/package/browserfriend |

X handles can be at most 15 characters. `browserfriend` is 13; `BrowserFriendAI` and `browserfriendhq` are exactly 15.

## Files

| File | Used for | Size |
| --- | --- | --- |
| `x/header-1500x500.png` | X header | 1500 × 500 |
| `render.mjs` | Draws the X header: `node assets/social/render.mjs` | n/a |
| `../brand/icon-512.png` | Profile picture | 512 × 512 |
| `site/og.mjs`, `site/src/lib/seo.mjs` | The link-preview cards, `/og/<page>.png`, drawn at every build | 1200 × 630 |

The profile picture is the brand icon, not a copy, so the icon looks the same everywhere. X lays the profile picture over the lower left of the header, so the header's words start right of it.

## Profile text

**Name:** browserfriend

**X bio (160 max):**
> Open-source browser MCP server. Your AI agent uses a real Chrome like a person: human pace, hard to tell from a person, far fewer tokens. Apache-2.0.

**X website:** https://browserfriend.pages.dev

Every claim must match the site: open source under Apache-2.0, a real visible Chrome, human-paced input, the token figures in the README's benchmark. Change the site first, then these.

## Link-preview cards

When a page is shared (X, LinkedIn, Slack, Discord, iMessage and the rest), the platform shows its `og:image`. Each page has its own card: the brand, the page's heading, its description, and the mouse. The words and the alt text both come from `card()` in `site/src/lib/seo.mjs`, so they always agree; `npm run check` (`site/seo-audit.mjs`) fails a page whose card is missing, isn't 1200 × 630, or whose `og:image:alt` and `twitter:image:alt` aren't the card's alt text.
