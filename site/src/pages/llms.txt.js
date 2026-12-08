// llms.txt is the repository's own, with its GitHub links pointing at the site's Markdown pages.
import { REPO } from "../lib/config.mjs";
import { absoluteURL, siteURL } from "../lib/links.mjs";
import { read } from "../lib/repo.mjs";

export function GET() {
  const githubLink = new RegExp(`${REPO}/blob/main/([^)\\s]+)`, "g");
  const text = read("llms.txt").replace(githubLink, (url, path) => {
    const page = siteURL(path);

    return page ? absoluteURL(page) : url;
  });

  return new Response(text);
}
