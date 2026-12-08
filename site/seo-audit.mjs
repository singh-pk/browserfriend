// The search and answer-engine audit of the built site (_site/), run by check.mjs. Lighthouse's SEO category
// covers only the basics (title, description, crawlable links, status code), so this checks the rest, in
// three groups, as Interview Magnet's site does:
//   SEO  what search engines need: titles and descriptions that fit, canonical addresses, complete social
//        cards with their own pictures, icons and a web manifest, the sitemap, robots.txt, a noindex 404
//   GEO  what AI assistants need to read and cite the site: llms.txt, a Markdown copy of every page, AI
//        crawlers allowed, real text in the HTML before any script runs, figures that agree everywhere
//   AEO  what answer engines lift answers from: JSON-LD that parses and matches the visible page (the app,
//        its features, the FAQ, breadcrumbs), question headings with short direct answers
// Each check passes or fails; a group's score is the share that pass.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { SITE, pages } from "./src/lib/repo.mjs";
import { detect, release, tagline, why } from "./src/lib/landing.mjs";
import { X_CREATOR, X_SITE, card, cardFile, meta } from "./src/lib/seo.mjs";

const AI_BOTS = [
  "OAI-SearchBot",
  "ChatGPT-User",
  "GPTBot",
  "Claude-SearchBot",
  "Claude-User",
  "ClaudeBot",
  "PerplexityBot",
  "Perplexity-User",
  "Google-Extended",
  "Applebot-Extended",
];
const decode = (s) =>
  s
    .replace(/&nbsp;/g, " ")
    .replace(/&#39;/g, "'")
    .replace(/&quot;/g, '"')
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&amp;/g, "&");
const text = (h) =>
  decode(h.replace(/<[^>]+>/g, " "))
    .replace(/\s+/g, " ")
    .trim();
const words = (s) => s.split(" ").filter(Boolean).length;

export function audit(OUT) {
  const out = [];
  const check = (group, name, ok, detail = "") => out.push({ group, name, ok: !!ok, detail });
  const read = (f) => readFileSync(join(OUT, f), "utf8");
  const has = (u) => existsSync(join(OUT, u.startsWith(SITE) ? u.slice(SITE.length) : u));
  const fileOf = (path) => (path === "/" ? "index.html" : path.slice(1) + ".html");
  const paths = ["/", ...pages().map((p) => p.url)];
  const html = Object.fromEntries(paths.map((p) => [p, read(fileOf(p))]));
  const metaOf = (h, key) => {
    const m = h.match(new RegExp(`<meta (?:name|property)="${key}" content="([^"]*)"`));
    return m && decode(m[1]);
  };
  const linkOf = (h, rel, type) =>
    h.match(new RegExp(`<link rel="${rel}"${type ? ` type="${type}"` : ""} href="([^"]*)"`))?.[1];
  const graphOf = (h) =>
    [...h.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)].flatMap((m) => {
      const j = JSON.parse(m[1]);
      return j["@graph"] ?? [j];
    });

  /* ---------- SEO ---------- */
  const titles = paths.map((p) => text(html[p].match(/<title>([\s\S]*?)<\/title>/)[1]));
  const descs = paths.map((p) => metaOf(html[p], "description") ?? "");
  paths.forEach((p, i) => {
    const h = html[p],
      url = SITE + p,
      alt = card(p).alt,
      image = metaOf(h, "og:image") ?? "";
    check(
      "SEO",
      `${p}: title is 30–65 characters`,
      titles[i].length >= 30 && titles[i].length <= 65,
      `${titles[i].length}: ${titles[i]}`,
    );
    check(
      "SEO",
      `${p}: description is 70–160 characters`,
      descs[i].length >= 70 && descs[i].length <= 160,
      `${descs[i].length}`,
    );
    check(
      "SEO",
      `${p}: title and description are the ones in src/lib/seo.mjs`,
      titles[i] === meta(p).title && descs[i] === meta(p).description,
    );
    check(
      "SEO",
      `${p}: canonical is its own absolute address`,
      linkOf(h, "canonical") === url,
      linkOf(h, "canonical"),
    );
    check("SEO", `${p}: lang="en-US"`, /<html lang="en-US"[\s>]/.test(h));
    check("SEO", `${p}: exactly one h1`, (h.match(/<h1[\s>]/g) || []).length === 1);
    check(
      "SEO",
      `${p}: social card complete (og:title, description, url, locale, image with type, size and alt; twitter:card, image:alt, creator${X_SITE ? ", site" : ""})`,
      metaOf(h, "og:title") &&
        metaOf(h, "og:description") &&
        metaOf(h, "og:url") === url &&
        metaOf(h, "og:locale") === "en_US" &&
        image === SITE + cardFile(p) &&
        metaOf(h, "og:image:type") === "image/png" &&
        metaOf(h, "og:image:width") === "1200" &&
        metaOf(h, "og:image:height") === "630" &&
        metaOf(h, "og:image:alt") === alt &&
        metaOf(h, "twitter:card") === "summary_large_image" &&
        metaOf(h, "twitter:image:alt") === alt &&
        metaOf(h, "twitter:creator") === `@${X_CREATOR}` &&
        metaOf(h, "twitter:site") === (X_SITE ? `@${X_SITE}` : null),
    );
    const png = has(image) && readFileSync(join(OUT, image.slice(SITE.length)));
    const size =
      png && png.toString("ascii", 12, 16) === "IHDR"
        ? `${png.readUInt32BE(16)}x${png.readUInt32BE(20)}`
        : "missing";
    check("SEO", `${p}: its own card, ${cardFile(p)}, is a 1200x630 PNG`, size === "1200x630", size);
    const icons = [
      linkOf(h, "icon", "image/svg+xml") ??
        h.match(/<link rel="icon" href="([^"]+)" type="image\/svg\+xml"/)?.[1],
      h.match(/<link rel="icon" href="([^"]+)" sizes="32x32"/)?.[1],
      linkOf(h, "apple-touch-icon"),
      linkOf(h, "manifest"),
    ];
    check(
      "SEO",
      `${p}: icons (SVG, 32 px, Apple touch) and the web manifest are linked and exist`,
      icons.every((u) => u && has(u)),
      icons.join(" "),
    );
  });
  check("SEO", "titles are unique", new Set(titles).size === titles.length);
  check("SEO", "descriptions are unique", new Set(descs).size === descs.length);
  const manifest = JSON.parse(read("manifest.webmanifest"));
  check(
    "SEO",
    "web manifest: name, colours, and 192, 512 and maskable icons that exist",
    manifest.name === "browserfriend" &&
      manifest.theme_color &&
      manifest.background_color &&
      ["192x192", "512x512"].every((s) => manifest.icons.some((i) => i.sizes === s)) &&
      manifest.icons.some((i) => i.purpose === "maskable") &&
      manifest.icons.every((i) => has(i.src)),
  );
  const sitemap = [...read("sitemap.xml").matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]);
  check(
    "SEO",
    "sitemap lists every page, at its canonical address, and nothing else",
    sitemap.join() === paths.map((p) => SITE + p).join(),
    sitemap.join(" "),
  );
  const robots = read("robots.txt");
  check(
    "SEO",
    "robots.txt allows everything and names the sitemap",
    !/^Disallow:\s*\S/m.test(robots) && robots.includes(`Sitemap: ${SITE}/sitemap.xml`),
  );
  check(
    "SEO",
    "the 404 page is noindex and not in the sitemap",
    /<meta name="robots" content="noindex">/.test(read("404.html")) &&
      !sitemap.some((u) => u.includes("404")),
  );

  /* ---------- GEO ---------- */
  const llms = read("llms.txt");
  check(
    "GEO",
    "llms.txt follows llmstxt.org: H1, summary blockquote, link sections",
    /^# .+\n\n> .+\n/.test(llms) && /\n## /.test(llms),
  );
  check(
    "GEO",
    "llms.txt's summary names the product, the main hosts and the licence",
    ["browserfriend", "MCP", "Claude Code", "Codex", "Cursor", "Apache-2.0"].every((w) =>
      llms.split("\n")[2].includes(w),
    ),
  );
  const mdFiles = ["llms.txt", "llms-full.txt", "index.md", ...pages().map((p) => p.url.slice(1) + ".md")];
  const broken = mdFiles
    .flatMap((f) =>
      [...read(f).matchAll(/\]\((https?:[^)\s]+)\)/g)].map((m) => [f, m[1].replace(/#.*$/, "")]),
    )
    .filter(
      ([, u]) =>
        u.startsWith(SITE + "/") && !has(u.slice(SITE.length)) && !has(u.slice(SITE.length) + ".html"),
    );
  check(
    "GEO",
    "every site link in llms.txt, llms-full.txt and the .md copies resolves",
    !broken.length,
    broken.map((b) => b.join(" → ")).join(", "),
  );
  check(
    "GEO",
    "every page links its Markdown copy (rel=alternate type=text/markdown), which exists",
    paths.every((p) => {
      const md = linkOf(html[p], "alternate", "text/markdown");
      return md && has(md);
    }),
  );
  for (const bot of AI_BOTS)
    check(
      "GEO",
      `robots.txt allows ${bot}`,
      new RegExp(`User-agent: ${bot}\\n(User-agent: .*\\n)*Allow: /`).test(robots),
    );
  // Assistants that fetch a page often run no script: the HTML alone must say what the product is.
  const bare = text(
    html["/"].replace(/<!--[\s\S]*?-->/g, "").replace(/<(script|style|svg|template)[\s\S]*?<\/\1>/g, ""),
  );
  check(
    "GEO",
    "the home page has 600+ words before any script runs",
    words(bare) >= 600,
    `${words(bare)} words`,
  );
  const md = read("index.md"),
    page = text(html["/"]);
  const ratios = [...tagline[0].matchAll(/([\d.]+)× fewer/g)].map((m) => `${m[1]}×`);
  for (const r of ratios)
    check(
      "GEO",
      `the home page, index.md and llms.txt agree: ${r} fewer tokens`,
      page.includes(r) && md.includes(r) && llms.includes(r),
    );
  check(
    "GEO",
    `the home page and index.md agree: ${detect.length} bot-detection tests`,
    page.includes(`${detect.length} bot-detection tests`) &&
      md.includes(`${detect.length} bot-detection tests`),
  );
  check("GEO", "the home page shows the current release", page.includes(release));

  /* ---------- AEO ---------- */
  const graph = Object.fromEntries(paths.map((p) => [p, graphOf(html[p])]));
  const type = (p, t) => graph[p].find((x) => x["@type"] === t);
  for (const p of paths) {
    const site = type(p, "WebSite"),
      webpage = type(p, "WebPage");
    check(
      "AEO",
      `${p}: WebSite and WebPage declared and linked, with the maker`,
      site &&
        webpage?.url === SITE + p &&
        webpage.isPartOf?.["@id"] === site["@id"] &&
        type(p, "Person")?.url === `https://x.com/${X_CREATOR}`,
    );
  }
  const app = type("/", "SoftwareApplication");
  check(
    "AEO",
    "SoftwareApplication has name, description, category, OS, version, licence, repository, free offer, image and profiles",
    app?.name === "browserfriend" &&
      app.description &&
      app.applicationCategory &&
      app.operatingSystem &&
      app.softwareVersion === release.replace(/^v/, "") &&
      app.license &&
      app.codeRepository &&
      app.offers?.price === "0" &&
      app.image &&
      app.sameAs?.length &&
      app.author,
  );
  const tiles = [...html["/"].matchAll(/<li class="card tile[^"]*">[\s\S]*?<h3>([\s\S]*?)<\/h3>/g)].map((m) =>
    text(m[1]),
  );
  check(
    "AEO",
    "featureList matches the visible features",
    JSON.stringify(app?.featureList) === JSON.stringify(tiles) && tiles.length === why.length,
    tiles.join(" | "),
  );
  for (const p of paths.slice(1)) {
    const crumbs = type(p, "BreadcrumbList")?.itemListElement ?? [];
    check(
      "AEO",
      `${p}: TechArticle and breadcrumbs (home > docs${p === "/docs" ? "" : " > page"})`,
      type(p, "TechArticle")?.url === SITE + p &&
        crumbs[0]?.item === `${SITE}/` &&
        crumbs.at(-1)?.item === SITE + p,
    );
  }
  const faqHtml = html["/docs/faq"];
  const visible = [
    ...faqHtml.matchAll(/<h3 id="[^"]+">([\s\S]*?)<\/h3>([\s\S]*?)(?=<h[23] |<hr|<\/article>)/g),
  ].map(([, q, a]) => [text(q), a]);
  const ldFaq = (type("/docs/faq", "FAQPage")?.mainEntity ?? []).map((q) => q.name);
  check(
    "AEO",
    "FAQPage has every visible question, word for word",
    visible.length > 0 && JSON.stringify(ldFaq) === JSON.stringify(visible.map((v) => v[0])),
    `${ldFaq.length} of ${visible.length}`,
  );
  check(
    "AEO",
    "FAQ headings are questions",
    visible.every(([q]) => q.endsWith("?")),
  );
  const long = visible
    .filter(([, a]) => words(text(a.match(/<p>([\s\S]*?)<\/p>/)?.[1] ?? "")) > 60)
    .map(([q]) => q);
  check(
    "AEO",
    "each FAQ answer leads with a direct answer (first paragraph under 60 words)",
    !long.length,
    long.join(" | "),
  );
  return out;
}

export const report = (results) =>
  [...new Set(results.map((r) => r.group))]
    .map((g) => {
      const rs = results.filter((r) => r.group === g),
        ok = rs.filter((r) => r.ok).length;
      return `${g} ${Math.round((100 * ok) / rs.length)} (${ok}/${rs.length})`;
    })
    .join(" · ");
