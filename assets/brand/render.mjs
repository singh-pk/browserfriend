#!/usr/bin/env bun
// Renders every icon from the two SVG originals, with headless Chrome:
//
//   bun assets/brand/render.mjs
//
// logo.svg is the rounded tile: the icon wherever it is shown as it is (the plugins, the README, the
// favicon, the web manifest's icons). app-icon.svg is the same drawing full bleed, for platforms that cut
// their own shape: the iPhone home screen and the manifest's maskable icon.
// Needs Chrome (or set CHROME=/path/to/chrome).
// Rendering differs a little between Chrome versions, so the icons are committed, not rebuilt in CI. The
// script also writes rendered.json: each SVG's SHA-256 and every file made from it, with its size. go test
// fails if an SVG no longer matches it (run this again) or a file is missing or the wrong size.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "../..");
// Each icon: its SVG, its size in pixels, and the files it is written to.
const OUT = [
  ["logo.svg", 512, ["assets/brand/icon-512.png", "plugin/assets/icon.png"]],
  ["logo.svg", 192, ["assets/brand/icon-192.png"]],
  ["logo.svg", 32, ["assets/brand/icon-32.png"]],
  ["app-icon.svg", 180, ["assets/brand/apple-touch-icon.png"]],
  ["app-icon.svg", 512, ["assets/brand/icon-maskable-512.png"]],
];

// favicon.ico, for clients that ask for /favicon.ico whatever the page links: the logo at these sizes.
const FAVICON = ["logo.svg", [32, 48], "assets/brand/favicon.ico"];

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

// An .ico file holding PNG images, one per size (every browser since Windows Vista reads PNG inside .ico).
function ico(images) {
  const header = Buffer.alloc(6 + 16 * images.length);
  let offset = header.length;

  header.writeUInt16LE(1, 2);
  header.writeUInt16LE(images.length, 4);
  images.forEach(({ size, png }, i) => {
    const at = 6 + 16 * i;

    header.writeUInt8(size % 256, at);
    header.writeUInt8(size % 256, at + 1);
    header.writeUInt16LE(1, at + 4);
    header.writeUInt16LE(32, at + 6);
    header.writeUInt32LE(png.length, at + 8);
    header.writeUInt32LE(offset, at + 12);
    offset += png.length;
  });

  return Buffer.concat([header, ...images.map(({ png }) => png)]);
}

const sha256 = (data) => createHash("sha256").update(data).digest("hex");

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const outputs = [];

  for (const [svg, size, files] of OUT) {
    const png = render(svg, size);

    for (const file of files) {
      writeFileSync(join(root, file), png);
      outputs.push({ file, from: svg, sizes: [size] });
    }
  }

  const [svg, sizes, file] = FAVICON;

  writeFileSync(join(root, file), ico(sizes.map((size) => ({ size, png: render(svg, size) }))));
  outputs.push({ file, from: svg, sizes });

  const sources = Object.fromEntries(
    [...new Set(outputs.map((output) => output.from))].map((name) => [name, sha256(readFileSync(join(here, name)))]),
  );

  writeFileSync(join(here, "rendered.json"), `${JSON.stringify({ sources, outputs }, null, 2)}\n`);
  console.log("icons written");
}
