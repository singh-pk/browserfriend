// Turns a docs page's Markdown, rendered by Astro, into the site's page. The Markdown is written for
// GitHub; the site differs in these ways:
//   0. The title is the page's sidebar name, which may be shorter than the Markdown's.
//   1. The navigation written for GitHub goes: the "← Docs" link and the list of the page's own sections
//      (the site has a sidebar and an "On this page" list).
//   2. Links to repository files go to the site's page for that file, or to the file on GitHub.
//   3. GitHub's alert boxes (> [!NOTE]) become the site's callouts.
//   4. A Mermaid diagram becomes the drawing of it in src/diagrams/, which must have been drawn from
//      exactly that Mermaid source (src/diagrams/<name>.mmd), so the two never disagree.
//   5. The overview's tables of pages become cards.
//   6. Code blocks get a bar naming the language, which holds the copy button.
// Anything else is shown as GitHub would show it.
import { readFileSync, existsSync } from "node:fs";
import { join } from "node:path";
import { SITE_DIR, linkTarget } from "./repo.mjs";

const ALERTS = {
  NOTE: ["note", "Note"],
  TIP: ["note", "Tip"],
  IMPORTANT: ["you", "Important"],
  WARNING: ["you", "Warning"],
  CAUTION: ["you", "Caution"],
};
const LANGS = {
  sh: "Terminal",
  bash: "Terminal",
  js: "JavaScript",
  javascript: "JavaScript",
  json: "JSON",
  jsonc: "JSON",
  csv: "CSV",
};
// The overview's icons, drawn like the homepage's (24 px grid, 1.6 px ink strokes).
const ICONS = {
  Install:
    '<path d="M12 4v11"/><path d="M7.5 10.5 12 15l4.5-4.5"/><path d="M4.5 16.5v2a1.5 1.5 0 0 0 1.5 1.5h12a1.5 1.5 0 0 0 1.5-1.5v-2"/>',
  Usage:
    '<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="M7 10l3 2.5L7 15"/><path d="M12.5 15H17"/>',
  Settings:
    '<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>',
  "How it works":
    '<rect x="3" y="9.5" width="6" height="5" rx="1.2"/><rect x="15" y="4" width="6" height="5" rx="1.2"/><rect x="15" y="15" width="6" height="5" rx="1.2"/><path d="M9 12h3m0 0V6.5h3M12 12v5.5h3"/>',
  "Bot detection":
    '<path d="M12 3.2 19 6v5.5c0 4.3-3 7.7-7 9.3-4-1.6-7-5-7-9.3V6z"/><path d="M9 12l2.2 2.2L15.2 10"/>',
  Comparison: '<path d="M4 20h16"/><path d="M6.5 20v-5M11 20V8M15.5 20v-8.5"/>',
  Security:
    '<rect x="5" y="10.5" width="14" height="9.5" rx="2"/><path d="M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5"/><path d="M12 14.5v2"/>',
  Embedding: '<path d="M8.5 7 3.5 12l5 5M15.5 7l5 5-5 5"/><path d="M13.5 5l-3 14"/>',
  FAQ: '<circle cx="12" cy="12" r="8.5"/><path d="M9.6 9.6a2.5 2.5 0 1 1 3.3 2.4c-.6.2-.9.7-.9 1.3v.4"/><path d="M12 16.6h.01"/>',
  file: '<path d="M7 3.5h6.5L18 8v11a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 6 19V5a1.5 1.5 0 0 1 1-1.5z"/><path d="M13.5 3.5V8H18"/><path d="M9 12.5h6M9 16h4"/>',
};
const unescape = (s) =>
  s
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, "&");

export function docHTML(html, from, title) {
  const name = from.replace(/^.*\//, "").replace(/\.md$/, "").toLowerCase();

  // 0. The title is the page's name in the sidebar ("Overview", "Comparison"), so the two always match;
  //    the Markdown keeps its own, fuller title for GitHub.
  if (title) html = html.replace(/<h1([^>]*)>[\s\S]*?<\/h1>/, `<h1$1>${title}</h1>`);

  // 1. GitHub-only navigation.
  html = html.replace(/<p><a href="(?:\.\.\/)?README\.md">←[^<]*<\/a><\/p>\s*/, "");
  html = html.replace(
    /(?:<p><strong>[^<]*<\/strong><\/p>\s*)?<ul>\s*(?:<li><a href="#[^"]*">(?:[^<]|<code>[^<]*<\/code>)*<\/a><\/li>\s*)+<\/ul>\s*/g,
    "",
  );

  // 2. Links.
  html = html.replace(/<a href="([^"]+)"/g, (_, href) => {
    const to = linkTarget(unescape(href), from);
    return `<a href="${to}"${/^https?:/.test(to) ? ' rel="noopener"' : ""}`;
  });

  // 3. Alerts.
  html = html.replace(
    /<blockquote>\s*<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*([\s\S]*?)<\/blockquote>/g,
    (_, kind, rest) => {
      const [cls, label] = ALERTS[kind];
      return `<div class="callout ${cls}" role="note"><p><strong class="label">${label}.</strong> ${rest}</div>`;
    },
  );
  if (/\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]/.test(html))
    throw new Error(`${from}: an alert the site can't show`);

  // 4. Diagrams.
  let n = 0;
  html = html.replace(/<pre[^>]*><code class="language-mermaid">([\s\S]*?)<\/code><\/pre>/g, (_, code) => {
    const file = join(SITE_DIR, "src/diagrams", `${name}${n++ ? `-${n}` : ""}`);
    const src = unescape(code.replace(/<[^>]+>/g, "")).trim();
    const mmd = file + ".mmd",
      svg = file + ".svg";
    if (!existsSync(mmd) || !existsSync(svg))
      throw new Error(`${from}: draw its Mermaid diagram as ${svg}, from the source saved in ${mmd}`);
    if (readFileSync(mmd, "utf8").trim() !== src)
      throw new Error(
        `${from}: its Mermaid diagram changed; redraw ${svg} and copy the new source into ${mmd}`,
      );
    return `<figure class="diagram">${readFileSync(svg, "utf8").trim()}</figure>`;
  });

  // 5. The docs overview: its tables of pages become cards, one per page, with the homepage's icons.
  if (from === "docs/README.md")
    html = html.replace(
      /<table>\s*<thead>[\s\S]*?<\/thead>\s*<tbody>([\s\S]*?)<\/tbody>\s*<\/table>/g,
      (table, body) => {
        const rows = [
          ...body.matchAll(
            /<tr>\s*<td><a href="([^"]+)"[^>]*>([^<]+)<\/a><\/td>\s*<td>([\s\S]*?)<\/td>\s*<\/tr>/g,
          ),
        ];
        if (!rows.length || rows.length !== body.split("<tr>").length - 1) return table;
        const files = rows.some(([, , name]) => name.includes("."));
        return (
          `<ul class="doc-cards${files ? " files" : ""}">` +
          rows
            .map(([, href, name, text]) => {
              const out = /^https?:/.test(href);
              return `<li><a href="${href}"${out ? ' rel="noopener"' : ""}><svg class="ico" viewBox="0 0 24 24" aria-hidden="true">${ICONS[files ? "file" : name] ?? ICONS.file}</svg><span><b>${name}${out ? " ↗" : ""}</b><span>${text}</span></span></a></li>`;
            })
            .join("") +
          "</ul>"
        );
      },
    );

  // 6. Code blocks sit in a small window with a bar that names the language and holds the copy button.
  html = html.replace(
    /<pre class="astro-code[^"]*"[^>]*data-language="([^"]*)"[^>]*>[\s\S]*?<\/pre>/g,
    (pre, lang) =>
      `<div class="code"><div class="code-bar"><span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>${LANGS[lang] ? `<span class="lang">${LANGS[lang]}</span>` : ""}</div>${pre}</div>`,
  );

  // Wide tables scroll inside their own box; each section heading links to itself.
  // A table's empty corner cell is a plain cell, not a header with no name.
  html = html.replace(/<th><\/th>/g, "<td></td>");
  html = html.replace(/<table>/g, '<div class="table"><table>').replace(/<\/table>/g, "</table></div>");
  html = html.replace(
    /<(h[23]) id="([^"]+)">([\s\S]*?)<\/\1>/g,
    (_, h, id, text) => `<${h} id="${id}"><a class="anchor" href="#${id}">${text}</a></${h}>`,
  );
  return html;
}
