// The docs collection: one entry per Markdown file in src/lib/docs.mjs (GROUPS), read where it is in the
// repository and rendered with the site's changes (src/lib/doc-html.mjs).
import { defineCollection } from "astro:content";
import { join } from "node:path";
import { docHTML } from "./lib/doc-html.mjs";
import { pages } from "./lib/docs.mjs";
import { ROOT, read } from "./lib/repo.mjs";

async function load({ store, renderMarkdown, generateDigest, watcher }) {
  store.clear();

  for (const page of pages()) {
    const body = read(page.path);
    const rendered = await renderMarkdown(body);

    rendered.html = docHTML(rendered.html, page.path, page.name);
    store.set({ id: page.path, data: { ...page }, body, rendered, digest: generateDigest(body) });
  }

  watcher?.add(join(ROOT, "docs"));
}

export const collections = { docs: defineCollection({ loader: { name: "repo-docs", load } }) };
