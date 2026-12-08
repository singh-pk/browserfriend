#!/usr/bin/env node
// Draws browserfriend's X header (1500 × 500) with headless Chrome, in the link-preview cards' style:
//
//   node assets/social/render.mjs
//
// X lays the profile picture over the lower left of the header, so the words start right of it.
// Like the brand PNGs, the result is committed: Chrome versions render it slightly differently.
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { screenshot } from "../brand/render.mjs";

const here = dirname(fileURLToPath(import.meta.url)), root = join(here, "../..");
const font = (family, file, style = "normal") => `@font-face{font-family:"${family}";src:url("file://${join(root, "site/src/fonts", file)}");font-weight:100 900;font-style:${style}}`;
const pip = readFileSync(join(root, "site/src/art/pip.svg"), "utf8");

const html = `<!doctype html><meta charset="utf-8"><style>${font("Geist", "geist.woff2")}${font("Serif", "source-serif-4-italic.woff2", "italic")}
html,body{margin:0;width:1500px;height:500px;background:#fffcf7;color:#0d1230;font-family:Geist;overflow:hidden}
.t{position:absolute;left:410px;top:0;bottom:0;width:680px;display:flex;flex-direction:column;justify-content:center}
.k{font-size:22px;font-weight:500;color:#1d3fd6}
h1{margin:12px 0 0;font-size:56px;white-space:nowrap;line-height:1.04;letter-spacing:-.045em;font-weight:600}
h1 i{font-family:Serif;font-weight:400;color:#1d3fd6;letter-spacing:-.02em}
p{margin:20px 0 0;font-size:23px;line-height:1.4;color:#464b63}
.s{position:absolute;right:56px;top:50px;bottom:50px;width:330px;border-radius:28px;border:2px solid #0d1230;background:#e2e9ff;box-shadow:6px 6px 0 #0d1230;display:grid;place-items:center}
.s svg{width:290px;height:auto}
</style>
<div class="t"><div class="k">Open-source browser MCP server</div><h1>Give your agent a browser<br>it uses <i>like a person.</i></h1>
<p>For Claude Code, Codex, Cursor and any MCP client.<br>Free and open source, Apache-2.0.</p></div>
<div class="s">${pip}</div>`;

writeFileSync(join(here, "x/header-1500x500.png"), screenshot(html, 1500, 500));
console.log("x/header-1500x500.png written");
