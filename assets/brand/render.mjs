#!/usr/bin/env node
// Renders the PNG icons from the two SVG originals, with headless Chrome:
//
//   node assets/brand/render.mjs
//
// logo.svg (the rounded tile) becomes icon-512.png, which is also the plugin's icon (plugin/assets/icon.png)
// and the README's logo. app-icon.svg (full bleed, because phones apply their own mask) becomes
// apple-touch-icon.png, icon-32.png, and the web manifest's icon-192.png and icon-maskable-512.png.
// Needs Chrome (or set CHROME=/path/to/chrome).
// Rendering differs a little between Chrome versions, so the PNGs are committed, not rebuilt in CI;
// site/check.mjs only checks that the plugin's copy is the same file as icon-512.png.
import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "../..");
const OUT = [
  ["logo.svg", 512, ["assets/brand/icon-512.png", "plugin/assets/icon.png"]],
  ["app-icon.svg", 180, ["assets/brand/apple-touch-icon.png"]],
  ["app-icon.svg", 32, ["assets/brand/icon-32.png"]],
  ["app-icon.svg", 192, ["assets/brand/icon-192.png"]],
  ["app-icon.svg", 512, ["assets/brand/icon-maskable-512.png"]],
];

export function chrome() {
  const found = [process.env.CHROME, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser", "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe"]
    .find(p => p && existsSync(p));
  if (!found) throw new Error("Chrome not found: set CHROME=/path/to/chrome");
  return found;
}

// One PNG of an HTML page at width x height, transparent where the page is.
export function screenshot(html, width, height) {
  const dir = mkdtempSync(join(tmpdir(), "bf-shot-"));
  try {
    writeFileSync(join(dir, "page.html"), html);
    execFileSync(chrome(), ["--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1",
      "--default-background-color=00000000", `--window-size=${width},${height}`, `--user-data-dir=${join(dir, "profile")}`,
      `--screenshot=${join(dir, "shot.png")}`, "file://" + join(dir, "page.html")], { stdio: "ignore" });
    return readFileSync(join(dir, "shot.png"));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

const render = (svg, size) => screenshot(`<!doctype html><style>html,body{margin:0;background:transparent}svg{display:block;width:${size}px;height:${size}px}</style>${readFileSync(join(here, svg), "utf8")}`, size, size);

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  for (const [svg, size, files] of OUT) {
    const png = render(svg, size);
    for (const f of files) writeFileSync(join(root, f), png);
  }
  console.log("icons written");
}
