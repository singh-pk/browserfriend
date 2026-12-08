// Small Markdown and HTML helpers for words the site takes from the repository.
import { linkTarget } from "./links.mjs";

export const escapeHTML = (text) => text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

// Inline Markdown to HTML: links (resolved for the site), bold, italics and code. Nothing else is expected.
export function inlineMarkdown(markdown, from = "README.md") {
  return escapeHTML(markdown)
    .replace(/`([^`]+)`/g, "<code>$1</code>")
    .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
    .replace(/\*([^*]+)\*/g, "<em>$1</em>")
    .replace(
      /\[([^\]]+)\]\(([^)]+)\)/g,
      (_, text, href) => `<a href="${linkTarget(href, from)}">${text}</a>`,
    );
}

// HTML as plain text: tags dropped, entities read, spaces collapsed.
export function plainText(html) {
  return html
    .replace(/<[^>]+>/g, "")
    .replace(/&#39;/g, "'")
    .replace(/&quot;/g, '"')
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&amp;/g, "&")
    .replace(/\s+/g, " ")
    .trim();
}
