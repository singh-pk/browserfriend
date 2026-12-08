// The link-preview cards (1200 × 630) shown when a page is shared: the page's title and description beside
// Pip, drawn with headless Chrome into _site/og/, named as each page's og:image says.
import { mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { screenshot } from "../assets/brand/render.mjs";
import { ROOT, SITE } from "./src/lib/repo.mjs";

const font = (family, file, style = "normal") => `@font-face{font-family:"${family}";src:url("file://${join(ROOT, "site/src/fonts", file)}");font-weight:100 900;font-style:${style}}`;
const esc = s => s.replace(/&/g, "&amp;").replace(/</g, "&lt;");
const unesc = s => s.replace(/&#39;/g, "'").replace(/&quot;/g, '"').replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&");

function card({ kicker, title, description }) {
  const logo = readFileSync(join(ROOT, "assets/brand/logo.svg"), "utf8");
  const pip = readFileSync(join(ROOT, "site/src/art/pip.svg"), "utf8");
  return `<!doctype html><meta charset="utf-8"><style>${font("Geist", "geist.woff2")}${font("Serif", "source-serif-4-italic.woff2", "italic")}
  html,body{margin:0;width:1200px;height:630px;background:#fbfaf7;color:#121a33;font-family:Geist}
  .c{position:absolute;inset:36px;border-radius:32px;border:2px solid #121a33;background:#fff;display:grid;grid-template-columns:1fr 380px;overflow:hidden}
  .t{padding:56px 0 56px 60px;display:flex;flex-direction:column}
  .b{display:flex;align-items:center;gap:14px;font-weight:600;font-size:30px;letter-spacing:-.02em}.b svg{width:48px;height:48px}
  .k{margin-top:auto;font-size:22px;color:#1f43b0;font-weight:500}
  h1{margin:10px 0 0;font-size:${title.length > 40 ? 54 : 72}px;line-height:1.04;letter-spacing:-.045em;font-weight:600}
  h1 i{font-family:Serif;font-weight:400;color:#1f43b0;letter-spacing:-.02em}
  p{margin:18px 0 0;font-size:24px;line-height:1.4;color:#4a5068;display:-webkit-box;-webkit-line-clamp:3;-webkit-box-orient:vertical;overflow:hidden}
  .s{background:linear-gradient(160deg,#dfe6fb,#ece4f8);border-left:2px solid #121a33;display:grid;place-items:center}.s svg{width:340px;height:auto}
  </style><div class="c"><div class="t"><div class="b">${logo}browserfriend</div><div class="k">${esc(kicker)}</div><h1>${title}</h1><p>${esc(description)}</p></div><div class="s">${pip}</div></div>`;
}

// Draws a card for every page that names one; returns how many.
export async function cards(root) {
  mkdirSync(join(root, "og"), { recursive: true });
  let n = 0;
  for (const f of readdirSync(root, { recursive: true }).filter(f => f.endsWith(".html"))) {
    const html = readFileSync(join(root, f), "utf8");
    const image = html.match(/<meta property="og:image" content="([^"]+)"/)?.[1];
    if (!image) continue;
    const title = unesc(html.match(/<meta property="og:title" content="([^"]+)"/)[1]);
    const description = unesc(html.match(/<meta property="og:description" content="([^"]+)"/)[1]);
    const home = f === "index.html";
    const page = home
      ? { kicker: "Open-source browser MCP server", title: "Give your AI agent a browser it uses <i>like a person.</i>", description }
      : { kicker: "Docs", title: esc(title.replace(/ · browserfriend docs$/, "")), description };
    writeFileSync(join(root, image.slice(SITE.length + 1)), screenshot(card(page), 1200, 630));
    n++;
  }
  return n;
}
