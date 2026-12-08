// Every page's Markdown in one file, for agents that read the whole site at once.
import { SITE, absoluteMarkdown, mdPath, pages, read } from "../lib/repo.mjs";

export function GET() {
  const all = [["README.md", "/"], ...pages().map((p) => [p.path, p.url])];
  return new Response(
    all
      .map(
        ([path, url]) => `<!-- ${SITE}${mdPath(url)} -->\n\n${absoluteMarkdown(read(path), path).trim()}\n`,
      )
      .join("\n\n"),
  );
}
