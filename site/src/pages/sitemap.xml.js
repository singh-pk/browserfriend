// Every page, for search engines, at the same address as its canonical link (the home page is SITE/).
import { SITE } from "../lib/config.mjs";
import { pages } from "../lib/docs.mjs";

export function GET() {
  const urls = ["/", ...pages().map((page) => page.url)].map(
    (path) => `<url><loc>${SITE}${path}</loc></url>`,
  );
  const xml = `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">${urls.join("")}</urlset>\n`;

  return new Response(xml, { headers: { "Content-Type": "application/xml" } });
}
