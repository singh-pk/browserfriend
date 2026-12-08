// The docs pages: which Markdown files the site shows, in what order, and what each is called.
import { posix } from "node:path";
import { siteURL } from "./links.mjs";
import { read } from "./repo.mjs";

// The sidebar, group by group. Each page is a Markdown file in the repository, shown at its own address.
export const GROUPS = [
  ["Start", ["docs/README.md", "docs/install.md", "docs/usage.md", "docs/settings.md"]],
  ["Understand", ["docs/how-it-works.md", "docs/bot-detection.md", "docs/comparison.md", "SECURITY.md"]],
  ["Build", ["docs/embedding.md"]],
  ["Help", ["docs/faq.md"]],
];

const OVERVIEW = {
  name: "Overview",
  text: "Every browserfriend guide: install, usage, settings, how it works, bot detection, the comparison, security, embedding and the FAQ",
};

// The overview's table rows that start with a link: [link text, link target, last cell].
function linkedRows(markdown) {
  const rows = markdown.matchAll(/^\| \[([^\]]+)\]\(([^)]+)\) \| (.+?) \|$/gm);

  return [...rows].map((row) => row.slice(1));
}

// Every docs page: its repository path, sidebar group, address, name and description. Names and
// descriptions come from the overview's table in docs/README.md.
export function pages() {
  const rows = linkedRows(read("docs/README.md")).map(([name, href, text]) => {
    return [posix.normalize(posix.join("docs", href)), { name, text }];
  });
  const rowFor = new Map([...rows, ["docs/README.md", OVERVIEW]]);

  return GROUPS.flatMap(([group, paths]) =>
    paths.map((path) => {
      const row = rowFor.get(path);

      if (!row) throw new Error(`docs/README.md has no row for ${path}`);

      // A row named by its file ("SECURITY.md") takes the file's own title ("Security") instead.
      const name = row.name.endsWith(".md") ? read(path).match(/^# (.+)$/m)[1] : row.name;
      const description = `${row.text.replaceAll("`", "")}.`;

      return { path, group, url: siteURL(path), name, description };
    }),
  );
}
