// robots.txt: every page is open to search engines and AI assistants, and the sitemap is at the
// site's own address.
import { SITE } from "../lib/config.mjs";

// AI search and assistant crawlers, named so the intent is explicit.
const AI_CRAWLERS = [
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

export function GET() {
  const text = [
    "# browserfriend. Everything here is public, for search engines and AI assistants alike.",
    "User-agent: *",
    "Allow: /",
    "",
    "# AI search and assistant crawlers, named so the intent is explicit.",
    ...AI_CRAWLERS.map((name) => `User-agent: ${name}`),
    "Allow: /",
    "",
    `Sitemap: ${SITE}/sitemap.xml`,
    "",
  ].join("\n");

  return new Response(text, { headers: { "Content-Type": "text/plain; charset=utf-8" } });
}
