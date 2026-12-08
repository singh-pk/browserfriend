// The link-preview cards (1200 × 630) shown when a page is shared: the card's words from src/lib/seo.mjs
// beside the mascot, drawn with headless Chrome into _site/og/, named as each page's og:image says. Each
// is cut to a palette of at most 256 colours, which leaves no visible difference on flat colour and text
// (no channel moves more than about 8 of 255) and makes the file about a third the size.
import { pngQuantizeSync } from "@napi-rs/image";
import { mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { screenshot } from "../assets/brand/render.mjs";
import { SITE } from "./src/lib/config.mjs";
import { escapeHTML } from "./src/lib/markdown.mjs";
import { ROOT } from "./src/lib/repo.mjs";
import { card } from "./src/lib/seo.mjs";
import { color } from "./src/lib/tokens.mjs";

const WIDTH = 1200;
const HEIGHT = 630;

function fontFace(family, file, style = "normal") {
  const url = `file://${join(ROOT, "site/src/fonts", file)}`;

  return `@font-face{font-family:"${family}";src:url("${url}");font-weight:100 900;font-style:${style}}`;
}

// A hyphenated word (bot-detection, prompt-injection) kept on one line rather than broken at its hyphen.
const keepHyphenatedWords = (html) =>
  html.replace(/\S+-\S+/g, (word) => `<span class="whole">${word}</span>`);

function cardHTML({ kicker, title, emphasis, description }) {
  const logo = readFileSync(join(ROOT, "assets/brand/logo.svg"), "utf8");
  const mascot = readFileSync(join(ROOT, "site/src/art/pip.svg"), "utf8");
  const heading = escapeHTML(title) + (emphasis ? ` <i>${escapeHTML(emphasis)}</i>` : "");
  const titleSize = title.length + emphasis.length > 40 ? 54 : 72;

  const style = `
    ${fontFace("Geist", "geist.woff2")}
    ${fontFace("Serif", "source-serif-4-italic.woff2", "italic")}
    html, body { margin: 0; width: ${WIDTH}px; height: ${HEIGHT}px; background: ${color("bg")}; color: ${color("ink")}; font-family: Geist; }
    .card { position: absolute; inset: 36px; display: grid; grid-template-columns: 1fr 380px; overflow: hidden;
      border: 2px solid ${color("edge")}; border-radius: 32px; background: ${color("surface")}; }
    .words { display: flex; flex-direction: column; padding: 56px 56px 56px 60px; }
    .brand { display: flex; align-items: center; gap: 14px; font-size: 30px; font-weight: 600; letter-spacing: -0.02em; }
    .brand svg { width: 48px; height: 48px; }
    .kicker { margin-top: auto; font-size: 22px; font-weight: 500; color: ${color("accent-2")}; }
    h1 { margin: 10px 0 0; font-size: ${titleSize}px; font-weight: 600; line-height: 1.04; letter-spacing: -0.045em; text-wrap: pretty; }
    h1 i { font-family: Serif; font-weight: 400; color: ${color("accent-2")}; letter-spacing: -0.02em; }
    p { margin: 18px 0 0; font-size: 24px; line-height: 1.4; color: ${color("ink2")}; text-wrap: pretty;
      display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
    .whole { white-space: nowrap; }
    .scene { display: grid; place-items: center; background: ${color("scene")}; border-left: 2px solid ${color("edge")}; }
    .scene svg { width: 340px; height: auto; }`;

  return `<!doctype html><meta charset="utf-8"><style>${style}</style>
    <div class="card">
      <div class="words">
        <div class="brand">${logo}browserfriend</div>
        <div class="kicker">${escapeHTML(kicker)}</div>
        <h1>${heading}</h1>
        <p>${keepHyphenatedWords(escapeHTML(description))}</p>
      </div>
      <div class="scene">${mascot}</div>
    </div>`;
}

// Headless Chrome now and then exits without a picture; one more try draws it.
function draw(html) {
  let png;

  try {
    png = screenshot(html, WIDTH, HEIGHT);
  } catch {
    png = screenshot(html, WIDTH, HEIGHT);
  }

  return pngQuantizeSync(png, { minQuality: 70, maxQuality: 95 });
}

// A built page's address: index.html is /, docs/usage.html is /docs/usage.
const pagePath = (file) =>
  file === "index.html" ? "/" : `/${file.replace(/\\/g, "/").replace(/\.html$/, "")}`;

// Draws a card for every built page that names one, and returns how many.
export function drawCards(root) {
  mkdirSync(join(root, "og"), { recursive: true });

  let drawn = 0;

  for (const file of readdirSync(root, { recursive: true }).filter((name) => name.endsWith(".html"))) {
    const html = readFileSync(join(root, file), "utf8");
    const image = html.match(/<meta property="og:image" content="([^"]+)"/)?.[1];

    if (!image) continue;

    writeFileSync(join(root, image.slice(SITE.length + 1)), draw(cardHTML(card(pagePath(file)))));
    drawn++;
  }

  return drawn;
}
