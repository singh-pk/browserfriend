// Where links in the repository's Markdown go once it's on the site: to the site's page for a file, or to
// the file on GitHub. Agents read the site's Markdown copies, so those get full addresses.
import { posix } from "node:path";
import { REPO, SITE } from "./config.mjs";
import { exists } from "./repo.mjs";

// A repository file's address on the site, or null if the site doesn't show it.
export function siteURL(path) {
  if (path === "README.md") return "/";

  if (path === "docs/README.md") return "/docs";

  if (path === "SECURITY.md") return "/docs/security";

  const docsPage = path.match(/^docs\/([a-z0-9-]+)\.md$/);

  return docsPage ? `/docs/${docsPage[1]}` : null;
}

// Where a link in a repository file goes, from the site: a page of the site, or the file on GitHub.
// `from` is the repository path of the file the link is in. External links and anchors stay as they are.
export function linkTarget(href, from) {
  if (/^[a-z]+:/i.test(href) || href.startsWith("#")) return href;

  const [path, anchor] = href.split("#");
  const hash = anchor ? `#${anchor}` : "";
  const file = posix.normalize(posix.join(posix.dirname(from), decodeURIComponent(path)));

  if (file.startsWith("..")) throw new Error(`${from}: link outside the repository: ${href}`);

  const page = siteURL(file);

  if (page) return page + hash;

  if (!exists(file)) throw new Error(`${from}: link to a missing file: ${href}`);

  const kind = file.endsWith("/") || !file.includes(".") ? "tree" : "blob";

  return `${REPO}/${kind}/main/${file}${hash}`;
}

// A page's Markdown copy: / is /index.md, /docs/usage is /docs/usage.md.
export const markdownPath = (page) => (page === "/" ? "/index.md" : `${page}.md`);

// A link as a full address, for the Markdown copies and llms.txt. A site page becomes its Markdown copy,
// without its anchor, since Markdown has no ids.
export function absoluteURL(url) {
  if (!url.startsWith("/")) return url;

  return SITE + markdownPath(url.split("#")[0]);
}

// Markdown with every relative link and image made absolute, for the .md copies. Code is left as written.
export function absoluteMarkdown(text, from) {
  let inFence = false;

  const absoluteLinks = (prose) =>
    prose
      .replace(/\]\(([^)\s]+)\)/g, (_, href) => `](${absoluteURL(linkTarget(href, from))})`)
      .replace(/(<img[^>]*src=")([^"]+)"/g, (_, start, src) => {
        return `${start}${linkTarget(src, from).replace("/blob/", "/raw/")}"`;
      });

  return text
    .split("\n")
    .map((line) => {
      if (/^\s*```/.test(line)) inFence = !inFence;

      if (inFence) return line;

      // Odd pieces are `inline code`.
      const pieces = line.split(/(`[^`]*`)/);

      return pieces.map((piece, i) => (i % 2 ? piece : absoluteLinks(piece))).join("");
    })
    .join("\n");
}
