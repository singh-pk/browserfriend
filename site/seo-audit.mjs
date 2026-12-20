// The search and answer-engine audit of the built site (_site/), run by check.mjs. Lighthouse's SEO category
// covers only the basics (title, description, crawlable links, status code), so this checks the rest, in
// three groups, as Interview Magnet's site does:
//   SEO  what search engines need: titles and descriptions that fit, canonical addresses, complete social
//        cards with their own pictures (small enough for WhatsApp, shown large in search), icons and a web
//        manifest, the sitemap, robots.txt, a noindex 404
//   GEO  what AI assistants need to read and cite the site: llms.txt, a Markdown copy of every page, AI
//        crawlers allowed, real text in the HTML before any script runs, figures that agree everywhere
//   AEO  what answer engines lift answers from: JSON-LD that parses and matches the visible page (the app,
//        its features, the FAQ, breadcrumbs), question headings with short direct answers
// Each check passes or fails; a group's score is the share that pass.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { SITE, X_CREATOR, X_SITE, xProfile } from "./src/lib/config.mjs";
import { pages } from "./src/lib/docs.mjs";
import { detectResults, reasons, release, tagline } from "./src/lib/landing.mjs";
import { card, cardFile, meta } from "./src/lib/seo.mjs";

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

const decode = (html) =>
  html
    .replace(/&nbsp;/g, " ")
    .replace(/&#39;/g, "'")
    .replace(/&quot;/g, '"')
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&amp;/g, "&");

// The visible text of some HTML, on one line.
const text = (html) =>
  decode(html.replace(/<[^>]+>/g, " "))
    .replace(/\s+/g, " ")
    .trim();

const words = (value) => value.split(" ").filter(Boolean).length;

// The built file a page's path is served from.
const fileOf = (path) => (path === "/" ? "index.html" : path.slice(1) + ".html");

function metaOf(html, key) {
  const match = html.match(new RegExp(`<meta (?:name|property)="${key}" content="([^"]*)"`));

  return match && decode(match[1]);
}

function linkOf(html, rel, type) {
  const typeAttribute = type ? ` type="${type}"` : "";

  return html.match(new RegExp(`<link rel="${rel}"${typeAttribute} href="([^"]*)"`))?.[1];
}

// Every JSON-LD node on a page, with any @graph flattened out.
const graphOf = (html) =>
  [...html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)].flatMap((match) => {
    const json = JSON.parse(match[1]);

    return json["@graph"] ?? [json];
  });

// The width and height of a PNG, read from its header, or "missing" when it is not one.
function pngSize(png) {
  if (!png || png.toString("ascii", 12, 16) !== "IHDR") return "missing";

  return `${png.readUInt32BE(16)}x${png.readUInt32BE(20)}`;
}

// How many words the first paragraph of an FAQ answer has.
const firstParagraphWords = (answer) => words(text(answer.match(/<p>([\s\S]*?)<\/p>/)?.[1] ?? ""));

export function audit(outDir) {
  const results = [];
  const check = (group, name, ok, detail = "") => results.push({ group, name, ok: !!ok, detail });
  const read = (file) => readFileSync(join(outDir, file), "utf8");
  const has = (url) => existsSync(join(outDir, url.startsWith(SITE) ? url.slice(SITE.length) : url));
  const paths = ["/", ...pages().map((page) => page.url)];
  const htmlByPath = Object.fromEntries(paths.map((path) => [path, read(fileOf(path))]));

  /* ---------- SEO ---------- */
  const titles = paths.map((path) => text(htmlByPath[path].match(/<title>([\s\S]*?)<\/title>/)[1]));
  const descriptions = paths.map((path) => metaOf(htmlByPath[path], "description") ?? "");

  paths.forEach((path, i) => {
    const html = htmlByPath[path];
    const url = SITE + path;
    const alt = card(path).alt;
    const image = metaOf(html, "og:image") ?? "";
    const title = titles[i];
    const description = descriptions[i];

    check(
      "SEO",
      `${path}: title is 30–65 characters`,
      title.length >= 30 && title.length <= 65,
      `${title.length}: ${title}`,
    );
    check(
      "SEO",
      `${path}: description is 70–160 characters`,
      description.length >= 70 && description.length <= 160,
      `${description.length}`,
    );
    check(
      "SEO",
      `${path}: title and description are the ones in src/lib/seo.mjs`,
      title === meta(path).title && description === meta(path).description,
    );
    check(
      "SEO",
      `${path}: canonical is its own absolute address`,
      linkOf(html, "canonical") === url,
      linkOf(html, "canonical"),
    );
    check("SEO", `${path}: lang="en-US"`, /<html lang="en-US"[\s>]/.test(html));
    check("SEO", `${path}: exactly one h1`, (html.match(/<h1[\s>]/g) || []).length === 1);
    check(
      "SEO",
      `${path}: social card complete (og:title, description, url, locale, image with type, size and alt; twitter:card, image:alt, creator${X_SITE ? ", site" : ""})`,
      metaOf(html, "og:title") &&
        metaOf(html, "og:description") &&
        metaOf(html, "og:url") === url &&
        metaOf(html, "og:locale") === "en_US" &&
        image === SITE + cardFile(path) &&
        metaOf(html, "og:image:type") === "image/png" &&
        metaOf(html, "og:image:width") === "1200" &&
        metaOf(html, "og:image:height") === "630" &&
        metaOf(html, "og:image:alt") === alt &&
        metaOf(html, "twitter:card") === "summary_large_image" &&
        metaOf(html, "twitter:image:alt") === alt &&
        metaOf(html, "twitter:creator") === `@${X_CREATOR}` &&
        metaOf(html, "twitter:site") === (X_SITE ? `@${X_SITE}` : null),
    );

    const png = has(image) && readFileSync(join(outDir, image.slice(SITE.length)));
    const size = pngSize(png);

    check("SEO", `${path}: its own card, ${cardFile(path)}, is a 1200x630 PNG`, size === "1200x630", size);
    check(
      "SEO",
      `${path}: its card is under 600 KB, the most WhatsApp shows`,
      png && png.length < 600 * 1024,
      png && `${Math.round(png.length / 1024)} KB`,
    );
    check(
      "SEO",
      `${path}: search may show its card large (robots max-image-preview:large)`,
      metaOf(html, "robots") === "max-image-preview:large",
    );

    const svgIcon =
      linkOf(html, "icon", "image/svg+xml") ??
      html.match(/<link rel="icon" href="([^"]+)" type="image\/svg\+xml"/)?.[1];
    const icons = [
      svgIcon,
      html.match(/<link rel="icon" href="([^"]+)" sizes="32x32"/)?.[1],
      linkOf(html, "apple-touch-icon"),
      linkOf(html, "manifest"),
    ];

    check(
      "SEO",
      `${path}: icons (SVG, 32 px, Apple touch) and the web manifest are linked and exist`,
      icons.every((icon) => icon && has(icon)),
      icons.join(" "),
    );
  });
  check("SEO", "titles are unique", new Set(titles).size === titles.length);
  check("SEO", "descriptions are unique", new Set(descriptions).size === descriptions.length);

  const manifest = JSON.parse(read("manifest.webmanifest"));

  check(
    "SEO",
    "web manifest: name, colours, and 192, 512 and maskable icons that exist",
    manifest.name === "browserfriend" &&
      manifest.theme_color &&
      manifest.background_color &&
      ["192x192", "512x512"].every((size) => manifest.icons.some((icon) => icon.sizes === size)) &&
      manifest.icons.some((icon) => icon.purpose === "maskable") &&
      manifest.icons.every((icon) => has(icon.src)),
  );

  const sitemap = [...read("sitemap.xml").matchAll(/<loc>([^<]+)<\/loc>/g)].map((match) => match[1]);

  check(
    "SEO",
    "sitemap lists every page, at its canonical address, and nothing else",
    sitemap.join() === paths.map((path) => SITE + path).join(),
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
      !sitemap.some((url) => url.includes("404")),
  );

  /* ---------- GEO ---------- */
  const llms = read("llms.txt");

  check(
    "GEO",
    "llms.txt follows llmstxt.org: H1, summary blockquote, link sections",
    /^# .+\n\n> .+\n/.test(llms) && /\n## /.test(llms),
  );

  const summary = llms.split("\n")[2];

  check(
    "GEO",
    "llms.txt's summary names the product, the main hosts and the licence",
    ["browserfriend", "MCP", "Claude Code", "Codex", "Cursor", "Apache-2.0"].every((name) =>
      summary.includes(name),
    ),
  );

  // An assistant that reads only llms.txt learns of a page only if it's listed there.
  const unlisted = pages().filter((page) => !llms.includes(`](${SITE}${page.url}.md)`));

  check(
    "GEO",
    "llms.txt lists every docs page",
    !unlisted.length,
    unlisted.map((page) => page.url).join(", "),
  );

  const markdownFiles = [
    "llms.txt",
    "llms-full.txt",
    "index.md",
    ...pages().map((page) => page.url.slice(1) + ".md"),
  ];
  const markdownLinks = markdownFiles.flatMap((file) =>
    [...read(file).matchAll(/\]\((https?:[^)\s]+)\)/g)].map((match) => [file, match[1].replace(/#.*$/, "")]),
  );
  const broken = markdownLinks.filter(([, url]) => {
    if (!url.startsWith(SITE + "/")) return false;

    const path = url.slice(SITE.length);

    return !has(path) && !has(path + ".html");
  });

  check(
    "GEO",
    "every site link in llms.txt, llms-full.txt and the .md copies resolves",
    !broken.length,
    broken.map((link) => link.join(" → ")).join(", "),
  );
  check(
    "GEO",
    "every page links its Markdown copy (rel=alternate type=text/markdown), which exists",
    paths.every((path) => {
      const markdownCopy = linkOf(htmlByPath[path], "alternate", "text/markdown");

      return markdownCopy && has(markdownCopy);
    }),
  );

  for (const bot of AI_BOTS) {
    check(
      "GEO",
      `robots.txt allows ${bot}`,
      new RegExp(`User-agent: ${bot}\\n(User-agent: .*\\n)*Allow: /`).test(robots),
    );
  }

  // Assistants that fetch a page often run no script: the HTML alone must say what the product is.
  const homeWithoutScripts = htmlByPath["/"]
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<(script|style|svg|template)[\s\S]*?<\/\1>/g, "");
  const bareWords = words(text(homeWithoutScripts));

  check("GEO", "the home page has 600+ words before any script runs", bareWords >= 600, `${bareWords} words`);

  const indexMarkdown = read("index.md");
  const homeText = text(htmlByPath["/"]);
  const ratios = [...tagline.sentence.matchAll(/([\d.]+)× fewer/g)].map((match) => `${match[1]}×`);

  for (const ratio of ratios) {
    check(
      "GEO",
      `the home page, index.md and llms.txt agree: ${ratio} fewer tokens`,
      homeText.includes(ratio) && indexMarkdown.includes(ratio) && llms.includes(ratio),
    );
  }

  const detectTests = `${detectResults.length} bot-detection tests`;

  check(
    "GEO",
    `the home page and index.md agree: ${detectTests}`,
    homeText.includes(detectTests) && indexMarkdown.includes(detectTests),
  );
  check("GEO", "the home page shows the current release", homeText.includes(release));

  /* ---------- AEO ---------- */
  const graphByPath = Object.fromEntries(paths.map((path) => [path, graphOf(htmlByPath[path])]));
  const nodeOf = (path, type) => graphByPath[path].find((node) => node["@type"] === type);

  for (const path of paths) {
    const site = nodeOf(path, "WebSite");
    const webpage = nodeOf(path, "WebPage");

    check(
      "AEO",
      `${path}: WebSite and WebPage declared and linked, with the maker`,
      site &&
        webpage?.url === SITE + path &&
        webpage.isPartOf?.["@id"] === site["@id"] &&
        nodeOf(path, "Person")?.url === xProfile(X_CREATOR),
    );
  }

  const app = nodeOf("/", "SoftwareApplication");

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

  const tiles = [...htmlByPath["/"].matchAll(/<li class="card tile[^"]*">[\s\S]*?<h3>([\s\S]*?)<\/h3>/g)].map(
    (match) => text(match[1]),
  );

  check(
    "AEO",
    "featureList matches the visible features",
    JSON.stringify(app?.featureList) === JSON.stringify(tiles) && tiles.length === reasons.length,
    tiles.join(" | "),
  );

  for (const path of paths.slice(1)) {
    const crumbs = nodeOf(path, "BreadcrumbList")?.itemListElement ?? [];

    check(
      "AEO",
      `${path}: TechArticle and breadcrumbs (home > docs${path === "/docs" ? "" : " > page"})`,
      nodeOf(path, "TechArticle")?.url === SITE + path &&
        crumbs[0]?.item === `${SITE}/` &&
        crumbs.at(-1)?.item === SITE + path,
    );
  }

  // Each visible FAQ entry as [question text, answer HTML].
  const faqHtml = htmlByPath["/docs/faq"];
  const visible = [
    ...faqHtml.matchAll(/<h3 id="[^"]+">([\s\S]*?)<\/h3>([\s\S]*?)(?=<h[23] |<hr|<\/article>)/g),
  ].map(([, question, answer]) => [text(question), answer]);
  const visibleQuestions = visible.map(([question]) => question);
  const ldQuestions = (nodeOf("/docs/faq", "FAQPage")?.mainEntity ?? []).map((entry) => entry.name);

  check(
    "AEO",
    "FAQPage has every visible question, word for word",
    visible.length > 0 && JSON.stringify(ldQuestions) === JSON.stringify(visibleQuestions),
    `${ldQuestions.length} of ${visible.length}`,
  );
  check(
    "AEO",
    "FAQ headings are questions",
    visibleQuestions.every((question) => question.endsWith("?")),
  );

  const longAnswers = visible
    .filter(([, answer]) => firstParagraphWords(answer) > 60)
    .map(([question]) => question);

  check(
    "AEO",
    "each FAQ answer leads with a direct answer (first paragraph under 60 words)",
    !longAnswers.length,
    longAnswers.join(" | "),
  );

  return results;
}

// One line per run: each group's score, then how many of its checks passed.
export const report = (results) =>
  [...new Set(results.map((result) => result.group))]
    .map((group) => {
      const inGroup = results.filter((result) => result.group === group);
      const passed = inGroup.filter((result) => result.ok).length;

      return `${group} ${Math.round((100 * passed) / inGroup.length)} (${passed}/${inGroup.length})`;
    })
    .join(" · ");
