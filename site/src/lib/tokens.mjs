// The design tokens, read from src/styles/tokens.css for the places CSS can't reach: the link-preview
// cards, the code theme, the manifest and the theme colour. The stylesheet stays the one place each
// value is written.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { SITE_DIR } from "./repo.mjs";

const stylesheet = readFileSync(join(SITE_DIR, "src/styles/tokens.css"), "utf8");
const root = stylesheet.match(/^:root \{([\s\S]*?)^\}/m)[1];
const tokens = new Map(
  [...root.matchAll(/^\s*--([\w-]+):\s*([^;]+);/gm)].map(([, name, value]) => [name, value]),
);

// A colour token's value, such as color("ink") for "#0d1230". Fails on a name that isn't a colour token.
export function color(name) {
  const value = tokens.get(name);

  if (!value?.startsWith("#")) throw new Error(`src/styles/tokens.css has no colour --${name}`);

  return value;
}
