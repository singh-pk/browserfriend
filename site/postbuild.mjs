// After the build, in _site/:
//   1. Every font is cut to the characters the site uses (fonts.mjs).
//   2. Each page's font preloads go into _headers, which Cloudflare sends as Early Hints.
//   3. The bot-detection results (detect/results/*.json) are copied to /results/, where the home page links.
//   4. /.well-known/security.txt points to the repository's private vulnerability reports.
//   5. Pagefind indexes the docs for search. Its ready-made search interfaces go: the site has its own.
//   6. Each page gets its link-preview card (/og/*.png), drawn with Chrome (og.mjs). Set NO_CARDS=1 to skip.
import {
  appendFileSync,
  copyFileSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import * as pagefind from "pagefind";
import { cutFonts } from "./fonts.mjs";
import { drawCards } from "./og.mjs";
import { REPO, SITE } from "./src/lib/config.mjs";
import { ROOT, list } from "./src/lib/repo.mjs";

const PRINTABLE_ASCII = String.fromCharCode(...Array.from({ length: 95 }, (_, i) => 32 + i), 160);

// 1. Every character the pages and scripts can show, and all of printable ASCII for what people type.
function usedCharacters(root, pages) {
  const scripts = readdirSync(join(root, "_astro"))
    .filter((file) => file.endsWith(".js"))
    .map((file) => readFileSync(join(root, "_astro", file), "utf8"));
  const used = PRINTABLE_ASCII + pages.map((page) => page.html).join("") + scripts.join("");

  return [...new Set(used)].join("");
}

// 2. Each page's font preloads, as _headers blocks.
function earlyHints(pages) {
  const preload = /<link rel="preload" href="([^"]+)" as="font" type="([^"]+)" crossorigin>/g;

  return pages
    .filter((page) => page.file !== "404.html")
    .map((page) => {
      const path = `/${page.file
        .replace(/\\/g, "/")
        .replace(/(^|\/)?index\.html$/, "")
        .replace(/\.html$/, "")}`;
      const links = [...page.html.matchAll(preload)].map(([, href, type]) => {
        return `  Link: <${href}>; rel=preload; as=font; type="${type}"; crossorigin\n`;
      });

      return `${path}\n${links.join("")}`;
    })
    .join("");
}

// 3. The bot-detection results.
function copyResults(root) {
  mkdirSync(join(root, "results"), { recursive: true });

  for (const file of list("detect/results").filter((name) => name.endsWith(".json"))) {
    copyFileSync(join(ROOT, "detect/results", file), join(root, "results", file));
  }
}

// 4. security.txt (RFC 9116), valid for a year from the build.
function writeSecurityTxt(root) {
  const year = 365 * 24 * 60 * 60 * 1000;
  const expires = new Date(Date.now() + year).toISOString().replace(/\.\d+Z$/, "Z");
  const lines = [
    `Contact: ${REPO}/security/advisories/new`,
    `Expires: ${expires}`,
    `Policy: ${SITE}/docs/security`,
    "Preferred-Languages: en",
    `Canonical: ${SITE}/.well-known/security.txt`,
  ];

  mkdirSync(join(root, ".well-known"), { recursive: true });
  writeFileSync(join(root, ".well-known/security.txt"), `${lines.join("\n")}\n`);
}

// 5. The search index, without Pagefind's own search interfaces, which the site doesn't load.
const PAGEFIND_INTERFACES = [
  "pagefind-ui.js",
  "pagefind-ui.css",
  "pagefind-modular-ui.js",
  "pagefind-modular-ui.css",
  "pagefind-component-ui.js",
  "pagefind-component-ui.css",
  "pagefind-highlight.js",
];

async function indexForSearch(root) {
  const { index } = await pagefind.createIndex();

  await index.addDirectory({ path: root });
  await index.writeFiles({ outputPath: join(root, "pagefind") });
  await pagefind.close();

  for (const file of PAGEFIND_INTERFACES) rmSync(join(root, "pagefind", file));
}

async function afterBuild({ dir, logger }) {
  const root = fileURLToPath(dir);
  const pages = readdirSync(root, { recursive: true })
    .filter((file) => file.endsWith(".html"))
    .map((file) => ({ file, html: readFileSync(join(root, file), "utf8") }));

  const fonts = await cutFonts(root, pages, usedCharacters(root, pages), logger);

  for (const page of pages) {
    for (const [oldName, newName] of fonts) page.html = page.html.replaceAll(oldName, newName);

    writeFileSync(join(root, page.file), page.html);
  }

  appendFileSync(join(root, "_headers"), earlyHints(pages));
  copyResults(root);
  writeSecurityTxt(root);
  await indexForSearch(root);

  if (!process.env.NO_CARDS) logger.info(`${drawCards(root)} link-preview cards drawn`);
}

export const postBuild = () => ({
  name: "browserfriend-postbuild",
  hooks: { "astro:build:done": afterBuild },
});
