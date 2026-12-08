// Every page, for search engines, at the same address as its canonical link (the home page is SITE/).
import { SITE, pages } from "../lib/repo.mjs";

export function GET() {
  const urls = ["/", ...pages().map((p) => p.url)].map((u) => `<url><loc>${SITE}${u}</loc></url>`).join("");
  return new Response(
    `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">${urls}</urlset>\n`,
    { headers: { "Content-Type": "application/xml" } },
  );
}
