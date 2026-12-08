// Each page as Markdown, for agents and "Copy page": /index.md is README.md, /docs/usage.md is
// docs/usage.md, with links made absolute (to the site's .md pages, or to the file on GitHub).
import { absoluteMarkdown, pages, read } from "../lib/repo.mjs";

export function getStaticPaths() {
  return [
    { params: { page: "index" }, props: { path: "README.md" } },
    ...pages().map((p) => ({ params: { page: p.url.slice(1) }, props: { path: p.path } })),
  ];
}
export const GET = ({ props }) => new Response(absoluteMarkdown(read(props.path), props.path));
