// llms.txt is the repository's own, with its GitHub links pointing at the site's Markdown pages.
import { REPO, absolute, read, siteURL } from "../lib/repo.mjs";

export function GET() {
  const text = read("llms.txt").replace(new RegExp(`${REPO}/blob/main/([^)\\s]+)`, "g"), (url, path) => {
    const page = siteURL(path);
    return page ? absolute(page) : url;
  });
  return new Response(text);
}
