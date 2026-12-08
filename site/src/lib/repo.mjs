// The repository's files, read at build time. Nothing is copied into site/; each page is built from the
// file it shows.
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

// The site's folder, found from where every site command runs (bun run build, dev, check). Not from this
// file's own place: Astro bundles it into .astro/ when it builds.
export const SITE_DIR = process.cwd();

if (!existsSync(join(SITE_DIR, "astro.config.mjs"))) {
  throw new Error("Run the site's commands from site/ (bun run build).");
}

export const ROOT = join(SITE_DIR, "..");

export const read = (path) => readFileSync(join(ROOT, path), "utf8");
export const exists = (path) => existsSync(join(ROOT, path));
export const list = (folder) => readdirSync(join(ROOT, folder));
