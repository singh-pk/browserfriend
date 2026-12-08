// After the build, in _site/:
//   1. Geist is cut to the characters the site uses and renamed from its new contents, so /_astro/* can be
//      cached for a year. Source Serif 4 is left whole: its licence reserves the name "Source" for the
//      unmodified font. Geist Mono is small and shows code people may paste, so it stays whole too.
//   2. Each page's font preloads go into _headers, which Cloudflare sends as Early Hints.
//   3. The bot-detection results (detect/results/*.json) are copied to /results/, where the home page links.
//   4. /.well-known/security.txt points to the repository's private vulnerability reports.
//   5. Pagefind indexes the docs for search.
//   6. Each page gets its link-preview card (/og/*.png), drawn with Chrome (og.mjs). Set NO_CARDS=1 to skip.
import { createHash } from "node:crypto";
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
import subsetFont from "subset-font";
import * as pagefind from "pagefind";
import { ROOT, REPO, SITE, list } from "./src/lib/repo.mjs";
import { cards } from "./og.mjs";

export const postBuild = () => ({
  name: "browserfriend-postbuild",
  hooks: {
    "astro:build:done": async ({ dir, logger }) => {
      const root = fileURLToPath(dir);
      const pages = readdirSync(root, { recursive: true })
        .filter((f) => f.endsWith(".html"))
        .map((f) => [f, readFileSync(join(root, f), "utf8")]);

      // 1. Geist: found by its @font-face, cut to every character in the pages and scripts, plus printable ASCII.
      const geist = pages[0][1].match(/font-family:Geist-[0-9a-f]+;src:url\("\/_astro\/fonts\/([^"]+)"/)?.[1];
      if (!geist) throw new Error("postbuild: no Geist @font-face in the pages");
      const scripts = readdirSync(join(root, "_astro"))
        .filter((f) => f.endsWith(".js"))
        .map((f) => readFileSync(join(root, "_astro", f), "utf8"));
      const text = [
        ...new Set(
          String.fromCharCode(...Array.from({ length: 95 }, (_, i) => 32 + i), 160) +
            pages.map((p) => p[1]).join("") +
            scripts.join(""),
        ),
      ].join("");
      const font = readFileSync(join(root, "_astro/fonts", geist));
      const cut = await subsetFont(font, text, { targetFormat: "woff2" });
      const name = createHash("sha256").update(cut).digest("hex").slice(0, 16) + ".woff2";
      writeFileSync(join(root, "_astro/fonts", name), cut);
      rmSync(join(root, "_astro/fonts", geist));
      logger.info(
        `Geist cut to ${text.length} characters: ${(font.length / 1024).toFixed(1)} KB to ${(cut.length / 1024).toFixed(1)} KB`,
      );

      // 2. Early Hints.
      let headers = "";
      for (const p of pages) {
        p[1] = p[1].replaceAll(geist, name);
        writeFileSync(join(root, p[0]), p[1]);
        if (p[0] === "404.html") continue;
        const links = [
          ...p[1].matchAll(/<link rel="preload" href="([^"]+)" as="font" type="([^"]+)" crossorigin>/g),
        ];
        const path =
          "/" +
          p[0]
            .replace(/\\/g, "/")
            .replace(/(^|\/)?index\.html$/, "")
            .replace(/\.html$/, "");
        headers +=
          `${path}\n` +
          links
            .map(([, href, type]) => `  Link: <${href}>; rel=preload; as=font; type="${type}"; crossorigin\n`)
            .join("");
      }
      appendFileSync(join(root, "_headers"), headers);

      // 3. Bot-detection results.
      mkdirSync(join(root, "results"), { recursive: true });
      for (const f of list("detect/results").filter((f) => f.endsWith(".json")))
        copyFileSync(join(ROOT, "detect/results", f), join(root, "results", f));

      // 4. security.txt (RFC 9116), valid for a year from the build.
      mkdirSync(join(root, ".well-known"), { recursive: true });
      const expires = new Date(Date.now() + 365 * 864e5).toISOString().replace(/\.\d+Z$/, "Z");
      writeFileSync(
        join(root, ".well-known/security.txt"),
        `Contact: ${REPO}/security/advisories/new\nExpires: ${expires}\nPolicy: ${SITE}/docs/security\nPreferred-Languages: en\nCanonical: ${SITE}/.well-known/security.txt\n`,
      );

      // 5. Search.
      const { index } = await pagefind.createIndex();
      await index.addDirectory({ path: root });
      await index.writeFiles({ outputPath: join(root, "pagefind") });
      await pagefind.close();

      // 6. Link-preview cards.
      if (!process.env.NO_CARDS) logger.info(`${await cards(root)} link-preview cards drawn`);
    },
  },
});
