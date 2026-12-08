// Turns a docs page's Markdown, rendered by Astro, into the site's page. The Markdown is written for
// GitHub; the site differs in four ways:
//   1. The navigation written for GitHub goes: the "← Docs" link and the list of the page's own sections
//      (the site has a sidebar and an "On this page" list).
//   2. Links to repository files go to the site's page for that file, or to the file on GitHub.
//   3. GitHub's alert boxes (> [!NOTE]) become the site's callouts.
//   4. A Mermaid diagram becomes the drawing of it in src/diagrams/, which must have been drawn from
//      exactly that Mermaid source (src/diagrams/<name>.mmd), so the two never disagree.
// Anything else is shown as GitHub would show it.
import { readFileSync, existsSync } from "node:fs";
import { join } from "node:path";
import { SITE_DIR, linkTarget } from "./repo.mjs";

const ALERTS = { NOTE: ["note", "Note"], TIP: ["note", "Tip"], IMPORTANT: ["you", "Important"], WARNING: ["you", "Warning"], CAUTION: ["you", "Caution"] };
const unescape = s => s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&");

export function docHTML(html, from) {
  const name = from.replace(/^.*\//, "").replace(/\.md$/, "").toLowerCase();

  // 1. GitHub-only navigation.
  html = html.replace(/<p><a href="(?:\.\.\/)?README\.md">←[^<]*<\/a><\/p>\s*/, "");
  html = html.replace(/(?:<p><strong>[^<]*<\/strong><\/p>\s*)?<ul>\s*(?:<li><a href="#[^"]*">(?:[^<]|<code>[^<]*<\/code>)*<\/a><\/li>\s*)+<\/ul>\s*/g, "");

  // 2. Links.
  html = html.replace(/<a href="([^"]+)"/g, (_, href) => {
    const to = linkTarget(unescape(href), from);
    return `<a href="${to}"${/^https?:/.test(to) ? ' rel="noopener"' : ""}`;
  });

  // 3. Alerts.
  html = html.replace(/<blockquote>\s*<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*([\s\S]*?)<\/blockquote>/g, (_, kind, rest) => {
    const [cls, label] = ALERTS[kind];
    return `<div class="callout ${cls}" role="note"><p><strong class="label">${label}.</strong> ${rest}</div>`;
  });
  if (/\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]/.test(html)) throw new Error(`${from}: an alert the site can't show`);

  // 4. Diagrams.
  let n = 0;
  html = html.replace(/<pre[^>]*><code class="language-mermaid">([\s\S]*?)<\/code><\/pre>/g, (_, code) => {
    const file = join(SITE_DIR, "src/diagrams", `${name}${n++ ? `-${n}` : ""}`);
    const src = unescape(code.replace(/<[^>]+>/g, "")).trim();
    const mmd = file + ".mmd", svg = file + ".svg";
    if (!existsSync(mmd) || !existsSync(svg)) throw new Error(`${from}: draw its Mermaid diagram as ${svg}, from the source saved in ${mmd}`);
    if (readFileSync(mmd, "utf8").trim() !== src) throw new Error(`${from}: its Mermaid diagram changed; redraw ${svg} and copy the new source into ${mmd}`);
    return `<figure class="diagram">${readFileSync(svg, "utf8").trim()}</figure>`;
  });

  // Wide tables scroll inside their own box; each section heading links to itself.
  // A table's empty corner cell is a plain cell, not a header with no name.
  html = html.replace(/<th><\/th>/g, "<td></td>");
  html = html.replace(/<table>/g, '<div class="table"><table>').replace(/<\/table>/g, "</table></div>");
  html = html.replace(/<(h[23]) id="([^"]+)">([\s\S]*?)<\/\1>/g, (_, h, id, text) => `<${h} id="${id}"><a class="anchor" href="#${id}">${text}</a></${h}>`);
  return html;
}
