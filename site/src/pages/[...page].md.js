// Each page as Markdown, for agents and "Copy page": /index.md is README.md, /docs/usage.md is
// docs/usage.md, with links made absolute (to the site's .md pages, or to the file on GitHub).
import { pages } from "../lib/docs.mjs";
import { absoluteMarkdown } from "../lib/links.mjs";
import { read } from "../lib/repo.mjs";

export function getStaticPaths() {
  const home = { params: { page: "index" }, props: { path: "README.md" } };
  const docs = pages().map((page) => ({ params: { page: page.url.slice(1) }, props: { path: page.path } }));

  return [home, ...docs];
}

export const GET = ({ props }) => new Response(absoluteMarkdown(read(props.path), props.path));
