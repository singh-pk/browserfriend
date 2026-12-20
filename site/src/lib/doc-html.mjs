// Turns a docs page's Markdown, rendered by Astro, into the site's page. The Markdown is written for
// GitHub; on the site:
//   1. The title is the page's sidebar name, which may be shorter than the Markdown's.
//   2. The navigation written for GitHub goes: the "← Docs" link and the list of the page's own sections
//      (the site has a sidebar and an "On this page" list).
//   3. Links to repository files go to the site's page for that file, or to the file on GitHub.
//   4. GitHub's alert boxes (> [!NOTE]) become the site's callouts.
//   5. A Mermaid diagram becomes the drawing of it in src/diagrams/, which must have been drawn from
//      exactly that Mermaid source (src/diagrams/<name>.mmd), so the two never disagree.
//   6. The overview's table of pages becomes a card for each page.
//   7. Code blocks get a bar naming the language, which holds the copy button.
//   8. A table cell of function signatures, like `type({ref, text, clear?})`, is set as a reference:
//      the name in bold, each parameter marked, the optional ones quieter; so is a paragraph of one
//      signature under a heading, as in docs/functions.md.
//   9. Wide tables scroll in their own box, and each section heading links to itself.
// Anything else is shown as GitHub would show it.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { docsIcon } from "./icons.mjs";
import { linkTarget } from "./links.mjs";
import { SITE_DIR } from "./repo.mjs";

const ALERTS = {
  NOTE: { tone: "note", label: "Note" },
  TIP: { tone: "note", label: "Tip" },
  IMPORTANT: { tone: "you", label: "Important" },
  WARNING: { tone: "you", label: "Warning" },
  CAUTION: { tone: "you", label: "Caution" },
};

const LANGUAGES = {
  sh: "Terminal",
  bash: "Terminal",
  js: "JavaScript",
  javascript: "JavaScript",
  json: "JSON",
  jsonc: "JSON",
  csv: "CSV",
  go: "Go",
  python: "Python",
};

const unescapeHTML = (text) =>
  text
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, "&");

const isExternal = (href) => /^https?:/.test(href);

function setTitle(html, title) {
  return html.replace(/<h1([^>]*)>[\s\S]*?<\/h1>/, `<h1$1>${title}</h1>`);
}

function removeGitHubNavigation(html) {
  const backLink = /<p><a href="(?:\.\.\/)?README\.md">←[^<]*<\/a><\/p>\s*/;
  const sectionList =
    /(?:<p><strong>[^<]*<\/strong><\/p>\s*)?<ul>\s*(?:<li><a href="#[^"]*">(?:[^<]|<code>[^<]*<\/code>)*<\/a><\/li>\s*)+<\/ul>\s*(?:<hr\s*\/?>\s*)?/g; // and the rule under the last list

  return html.replace(backLink, "").replace(sectionList, "");
}

function resolveLinks(html, from) {
  return html.replace(/<a href="([^"]+)"/g, (_, href) => {
    const target = linkTarget(unescapeHTML(href), from);

    return `<a href="${target}"${isExternal(target) ? ' rel="noopener"' : ""}`;
  });
}

function alertsToCallouts(html, from) {
  const alert = /<blockquote>\s*<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*([\s\S]*?)<\/blockquote>/g;
  const callouts = html.replace(alert, (_, kind, body) => {
    const { tone, label } = ALERTS[kind];

    return `<div class="callout ${tone}" role="note"><p><strong class="label">${label}.</strong> ${body}</div>`;
  });

  if (/\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]/.test(callouts)) {
    throw new Error(`${from}: an alert the site can't show`);
  }

  return callouts;
}

// The nth diagram of docs/usage.md is src/diagrams/usage.svg, then usage-2.svg, and so on.
function diagramsToDrawings(html, from) {
  const page = from.replace(/^.*\//, "").replace(/\.md$/, "").toLowerCase();
  let count = 0;

  return html.replace(/<pre[^>]*><code class="language-mermaid">([\s\S]*?)<\/code><\/pre>/g, (_, code) => {
    count++;

    const base = join(SITE_DIR, "src/diagrams", count === 1 ? page : `${page}-${count}`);
    const [sourceFile, drawingFile] = [`${base}.mmd`, `${base}.svg`];
    const source = unescapeHTML(code.replace(/<[^>]+>/g, "")).trim();

    if (!existsSync(sourceFile) || !existsSync(drawingFile)) {
      throw new Error(
        `${from}: draw its Mermaid diagram as ${drawingFile}, from the source saved in ${sourceFile}`,
      );
    }

    if (readFileSync(sourceFile, "utf8").trim() !== source) {
      throw new Error(
        `${from}: its Mermaid diagram changed; redraw ${drawingFile} and copy the new source into ${sourceFile}`,
      );
    }

    return `<figure class="diagram">${readFileSync(drawingFile, "utf8").trim()}</figure>`;
  });
}

function overviewToCards(html) {
  const table = /<table>\s*<thead>[\s\S]*?<\/thead>\s*<tbody>([\s\S]*?)<\/tbody>\s*<\/table>/g;
  const row = /<tr>\s*<td><a href="([^"]+)"[^>]*>([^<]+)<\/a><\/td>\s*<td>([\s\S]*?)<\/td>\s*<\/tr>/g;

  return html.replaceAll(table, (_, body) => {
    const cards = [...body.matchAll(row)].map(([, href, name, text]) => {
      const icon = `<svg class="ico" viewBox="0 0 24 24" aria-hidden="true">${docsIcon(name)}</svg>`;

      return `<li><a href="${href}">${icon}<span><b>${name}</b><span>${text}</span></span></a></li>`;
    });

    return `<ul class="doc-cards">${cards.join("")}</ul>`;
  });
}

function framedCode(html) {
  const block = /<pre class="astro-code[^"]*"[^>]*data-language="([^"]*)"[^>]*>[\s\S]*?<\/pre>/g;
  const dots = '<span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>';

  return html.replace(block, (pre, language) => {
    const label = LANGUAGES[language] ? `<span class="lang">${LANGUAGES[language]}</span>` : "";

    return `<div class="code"><div class="code-bar">${dots}${label}</div>${pre}</div>`;
  });
}

// A signature's bracketed parameters: each name (an optional one ends in ?) in a <var>, the brackets
// and commas between them in a quieter span.
function parameters(list) {
  return list.replace(/(\w+\??)|([^\w]+)/g, (_, name, punctuation) => {
    if (punctuation) return `<span class="p">${punctuation}</span>`;

    return name.endsWith("?") ? `<var class="optional">${name}</var>` : `<var>${name}</var>`;
  });
}

// A cell that holds only signatures, like <code>tabs()</code>, <code>close({tab})</code>, sets each on
// its own line. A signature may be a link, as in the functions page's list, and stays one.
function signatures(html) {
  const signature = /(<a [^>]*>)?<code>(\w+)\(([^<]*)\)<\/code>(?:<\/a>)?/;
  const cell = new RegExp(`<td>(${signature.source}(?:, ${signature.source})*)</td>`, "g");

  return html.replace(cell, (_, codes) => {
    const lines = [...codes.matchAll(new RegExp(signature, "g"))].map(([, link, name, list]) => {
      const code = `<code class="signature"><b>${name}</b>${parameters(`(${list})`)}</code>`;

      return link ? `${link}${code}</a>` : code;
    });

    return `<td class="signatures">${lines.join("")}</td>`;
  });
}

// A heading followed by a paragraph of only a signature, like <code>bf.type({ ref, text? })</code>: the
// signature is set as a reference line under it.
function signatureLines(html) {
  const line = /(<\/h3>\s*)<p><code>((?:\w+\.)?)(\w+)\(([^<]*)\)<\/code><\/p>/g;

  return html.replace(line, (_, heading, object, name, list) => {
    const quiet = object ? `<span class="p">${object}</span>` : "";

    return `${heading}<p class="signature-line"><code class="signature">${quiet}<b>${name}</b>${parameters(`(${list})`)}</code></p>`;
  });
}

// A table's empty corner cell is a plain cell, not a header with no name.
function scrollingTables(html) {
  return html
    .replace(/<th><\/th>/g, "<td></td>")
    .replace(/<table>/g, '<div class="table"><table>')
    .replace(/<\/table>/g, "</table></div>");
}

function linkedHeadings(html) {
  return html.replace(/<(h[23]) id="([^"]+)">([\s\S]*?)<\/\1>/g, (_, level, id, text) => {
    return `<${level} id="${id}"><a class="anchor" href="#${id}">${text}</a></${level}>`;
  });
}

// `from` is the page's repository path; `title` is its sidebar name.
export function docHTML(html, from, title) {
  let page = setTitle(html, title);

  page = removeGitHubNavigation(page);
  page = resolveLinks(page, from);
  page = alertsToCallouts(page, from);
  page = diagramsToDrawings(page, from);

  if (from === "docs/README.md") page = overviewToCards(page);

  page = framedCode(page);
  page = signatures(page);
  page = signatureLines(page);
  page = scrollingTables(page);

  return linkedHeadings(page);
}
