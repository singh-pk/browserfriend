// Where the site's words and numbers come from: files in this repository, read at build time.
// Nothing here is copied into site/; each page is built from the file it shows.
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { join, posix } from "node:path";

// The repository, found from site/, where every site command runs (npm run build, dev, check). Not from
// this file's own place: Astro bundles it into .astro/ when it builds.
export const SITE_DIR = process.cwd();
if (!existsSync(join(SITE_DIR, "astro.config.mjs")))
  throw new Error("Run the site's commands from site/ (npm run build).");
export const ROOT = join(SITE_DIR, "..");
export const REPO = "https://github.com/singh-pk/browserfriend";
export const SITE = "https://browserfriend.pages.dev";

export const read = (path) => readFileSync(join(ROOT, path), "utf8");
export const exists = (path) => existsSync(join(ROOT, path));
export const list = (dir) => readdirSync(join(ROOT, dir));

// The docs pages, in sidebar order. Each is a Markdown file in the repository, shown at its own address.
// Their names and descriptions come from the tables in docs/README.md (see pages() below).
export const GROUPS = [
  ["Start", ["docs/README.md", "docs/install.md", "docs/usage.md", "docs/settings.md"]],
  ["Understand", ["docs/how-it-works.md", "docs/bot-detection.md", "docs/comparison.md", "SECURITY.md"]],
  ["Build", ["docs/embedding.md"]],
  ["Help", ["docs/faq.md"]],
];

// A repository file's address on the site, or null if the site doesn't show it.
export function siteURL(path) {
  if (path === "README.md") return "/";
  if (path === "docs/README.md") return "/docs";
  if (path === "SECURITY.md") return "/docs/security";
  const m = path.match(/^docs\/([a-z0-9-]+)\.md$/);
  return m ? `/docs/${m[1]}` : null;
}

// Where a link in a repository file goes, from the site: a page of the site, or the file on GitHub.
// `from` is the repository path of the file the link is in. External links and anchors are left as they are.
export function linkTarget(href, from) {
  if (/^[a-z]+:/i.test(href) || href.startsWith("#")) return href;
  const [path, anchor] = href.split("#");
  const file = posix.normalize(posix.join(posix.dirname(from), decodeURIComponent(path)));
  if (file.startsWith("..")) throw new Error(`${from}: link outside the repository: ${href}`);
  const page = siteURL(file);
  if (page) return page + (anchor ? `#${anchor}` : "");
  if (!exists(file)) throw new Error(`${from}: link to a missing file: ${href}`);
  const kind = file.endsWith("/") || !file.includes(".") ? "tree" : "blob";
  return `${REPO}/${kind}/main/${file}` + (anchor ? `#${anchor}` : "");
}

// The same, as a full URL, for the Markdown copies and llms.txt that agents read off the site. A site page
// becomes its Markdown copy (/ is index.md, /docs/usage is docs/usage.md); its anchor is dropped, since
// Markdown has no ids.
export const absolute = (url) => (url.startsWith("/") ? SITE + mdPath(url.split("#")[0]) : url);
export const mdPath = (page) => (page === "/" ? "/index.md" : `${page}.md`);

// The rows of the Markdown tables in a file: [link text, link target, last cell] for rows that start with a link.
function linkRows(text) {
  return [...text.matchAll(/^\| \[([^\]]+)\]\(([^)]+)\) \| (.+?) \|$/gm)].map((m) => m.slice(1));
}

// Every docs page: its repository path, address, sidebar name and description.
export function pages() {
  const index = read("docs/README.md");
  const named = new Map(
    linkRows(index).map(([name, href, what]) => [posix.normalize(posix.join("docs", href)), { name, what }]),
  );
  named.set("docs/README.md", {
    name: "Overview",
    what: "Every browserfriend guide: install, usage, settings, how it works, bot detection, the comparison, security, embedding and the FAQ",
  });
  return GROUPS.flatMap(([group, paths]) =>
    paths.map((path) => {
      const n = named.get(path);
      if (!n) throw new Error(`docs/README.md has no row for ${path}`);
      // A row named by its file ("SECURITY.md") takes the file's own title ("Security") instead.
      const name = n.name.endsWith(".md") ? read(path).match(/^# (.+)$/m)[1] : n.name;
      return { path, group, url: siteURL(path), name, description: n.what.replace(/`/g, "") + "." };
    }),
  );
}

// Markdown with every relative link made absolute, for the .md copies.
export function absoluteMarkdown(text, from) {
  let fence = false;
  return text
    .split("\n")
    .map((line) => {
      if (/^\s*```/.test(line)) fence = !fence;
      if (fence) return line;
      // Odd pieces are `inline code`, left as written.
      return line
        .split(/(`[^`]*`)/)
        .map((piece, i) =>
          i % 2
            ? piece
            : piece
                .replace(/\]\(([^)\s]+)\)/g, (_, href) => `](${absolute(linkTarget(href, from))})`)
                .replace(
                  /(<img[^>]*src=")([^"]+)"/g,
                  (_, a, src) => `${a}${linkTarget(src, from).replace("/blob/", "/raw/")}"`,
                ),
        )
        .join("");
    })
    .join("\n");
}

// Cloudflare Web Analytics' site token. Public: it is sent with every page view. Empty until the site's
// analytics is set up; with none, the site loads no analytics.
export const ANALYTICS_TOKEN = "";
