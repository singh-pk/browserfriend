// Every page's Markdown in one file, for agents that read the whole site at once.
import { SITE } from "../lib/config.mjs";
import { pages } from "../lib/docs.mjs";
import { absoluteMarkdown, markdownPath } from "../lib/links.mjs";
import { read } from "../lib/repo.mjs";

export function GET() {
  const all = [{ path: "README.md", url: "/" }, ...pages()];
  const sections = all.map(({ path, url }) => {
    return `<!-- ${SITE}${markdownPath(url)} -->\n\n${absoluteMarkdown(read(path), path).trim()}\n`;
  });

  return new Response(sections.join("\n\n"));
}
