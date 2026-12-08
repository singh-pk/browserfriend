// What search engines, answer engines and link previews read about each page: its title and description,
// the words on its link-preview card (and the card's alt text, which must say the same), and the
// project's profiles elsewhere. check.mjs (seo.mjs's audit) holds every page to these.
import { REPO, SITE, pages } from "./repo.mjs";
import { detect, tagline } from "./landing.mjs";

// The project's profiles. X_SITE is browserfriend's own X account; leave it null until the account exists,
// and pages carry no twitter:site. X_CREATOR is the maker's account, credited in the footer.
export const X_SITE = null;
export const X_CREATOR = "heypksn";
export const NPM = "https://www.npmjs.com/package/browserfriend";
export const x = (handle) => `https://x.com/${handle}`;
export const PROFILES = [REPO, NPM, ...(X_SITE ? [x(X_SITE)] : [])];
export const MAKER = { "@type": "Person", "@id": `${SITE}/#maker`, name: `@${X_CREATOR}`, url: x(X_CREATOR) };

// How many times fewer tokens than a named server, as the README's tagline says it.
const fewer = (name) => tagline[0].match(new RegExp(`([\\d.]+)× fewer(?: tokens)? than ${name}`))?.[1];

// Titles stay within 65 characters and descriptions within 70–160, so results show them whole.
// Each docs page's name (its h1 and sidebar entry) is unchanged; this is only what search shows.
const META = {
  "/": [
    "browserfriend: a browser MCP server that browses like a person",
    `An open-source browser MCP server for AI agents: a real Chrome at a human pace, hard to tell from a person, with ${fewer("Chrome DevTools MCP")}× fewer tokens than Chrome DevTools MCP.`,
  ],
  "/docs": [
    "browserfriend docs: install, usage, settings and how it works",
    "The browserfriend docs: install it in any MCP client, see what your agent sends and gets back, change its settings, and learn how it works.",
  ],
  "/docs/install": ["Install browserfriend in Claude Code, Codex, Cursor or VS Code", null],
  "/docs/usage": ["Usage: the bf tool, functions and snapshots · browserfriend", null],
  "/docs/settings": ["Settings: pace, prompt-injection guard, limits · browserfriend", null],
  "/docs/how-it-works": [
    "How browserfriend works: human input and fewer tokens",
    "Why browserfriend looks like a person to websites and uses few tokens: its own normal Chrome, real input events, compact snapshots and a sandbox.",
  ],
  "/docs/bot-detection": [
    `Bot detection: tested on ${detect.length} public sites · browserfriend`,
    `How browserfriend is tested against ${detect.length} public bot-detection sites in a normal, visible Chrome, what each one says, and why it passes.`,
  ],
  "/docs/comparison": ["browserfriend vs Playwright MCP and Chrome DevTools MCP", null],
  "/docs/security": [
    "Security: prompt injection and reporting · browserfriend",
    "How browserfriend guards your agent against prompt injection in web pages, what it does not hide, and how to report a vulnerability.",
  ],
  "/docs/embedding": [
    "Embedding: browserfriend's browser in your own agent tool",
    "Put browserfriend's browser functions next to your own in one agent tool, from any language through MCP, or inside a Go program.",
  ],
  "/docs/faq": ["browserfriend FAQ: apps, bot detection, captchas and privacy", null],
};

// A page's title and description. A docs page with no description here keeps its row's in docs/README.md.
export function meta(path) {
  const page = pages().find((p) => p.url === path);
  const [title, description] = META[path] ?? [];
  return {
    title: title ?? `${page.name} · browserfriend docs`,
    description: description ?? page?.description,
  };
}

// The words on a page's link-preview card (og.mjs draws it) and its alt text, which says what the card shows.
export function card(path) {
  const { description } = meta(path);
  if (path === "/")
    return {
      kicker: "For Claude Code, Codex, Cursor and any MCP client",
      title: "Give your agent a browser it uses <i>like a person.</i>",
      description,
      alt: `browserfriend, the open-source browser MCP server: Give your agent a browser it uses like a person. ${description}`,
    };
  const name = pages().find((p) => p.url === path).name;
  return { kicker: "Docs", title: name, description, alt: `browserfriend docs: ${name}. ${description}` };
}
export const cardFile = (path) => `/og/${path === "/" ? "home" : path.slice(1).replace(/\//g, "-")}.png`;
