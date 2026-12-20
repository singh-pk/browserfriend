// What search engines, answer engines and link previews read about each page: its title and description,
// and the words on its link-preview card (whose alt text says the same).
// seo-audit.mjs holds every page to these.
import { pages } from "./docs.mjs";
import { biggestSaving, detectResults } from "./landing.mjs";

const sites = detectResults.length;

// Titles stay within 65 characters and descriptions within 70–160, so results show them whole. A docs
// page's name (its h1 and sidebar entry) is unchanged; this is only what search shows. A page with no
// description here keeps its row's in docs/README.md.
const META = {
  "/": {
    title: "browserfriend, a browser MCP server that browses like a person",
    description: `An open-source browser MCP server for AI agents. A real Chrome at a human pace, hard to tell from a person, with ${biggestSaving.times}× fewer tokens than ${biggestSaving.server}.`,
  },
  "/docs": {
    title: "browserfriend docs, from quickstart to reference",
    description:
      "The browserfriend docs, with a quickstart, install for any MCP client, guides, every function and setting, and how it works.",
  },
  "/docs/quickstart": { title: "Quickstart for browserfriend, your agent's first page" },
  "/docs/install": { title: "Install browserfriend in Claude Code, Codex, Cursor or VS Code" },
  "/docs/usage": { title: "Working with your agent, sign-ins and captchas · browserfriend" },
  "/docs/programs": { title: "Writing browserfriend programs, with recipes and saved programs" },
  "/docs/shell": { title: "Run browserfriend programs from a shell or a script" },
  "/docs/functions": { title: "browserfriend's bf API reference, every function with examples" },
  "/docs/settings": { title: "browserfriend settings, every option and its default" },
  "/docs/commands": { title: "browserfriend commands, flags, files and config reference" },
  "/docs/how-it-works": {
    title: "How browserfriend looks human and uses fewer tokens",
    description:
      "Why browserfriend looks like a person to websites and uses few tokens, with its own normal Chrome, real input events, compact snapshots and a sandbox.",
  },
  "/docs/bot-detection": {
    title: `browserfriend tested on ${sites} public bot-detection sites`,
    description: `How browserfriend is tested on ${sites} public bot-detection sites and on real sites behind bot protection, what each says, and why it passes.`,
  },
  "/docs/comparison": {
    title: "browserfriend vs Playwright MCP and Chrome DevTools MCP",
    description:
      "Tokens, turns, speed and cost for browserfriend, Playwright MCP, Chrome DevTools MCP, browser-use and four browser CLIs on the same 10 tasks.",
  },
  "/docs/security": {
    title: "browserfriend security, prompt injection and your accounts",
    description:
      "How browserfriend guards your agent against prompt injection, keeps it to what you intend in your accounts, and how to report a vulnerability.",
  },
  "/docs/embedding": {
    title: "Embed browserfriend's browser in your own agent tool",
    description:
      "Put browserfriend's browser functions next to your own in one agent tool, from any language through MCP, or inside a Go program.",
  },
  "/docs/faq": { title: "browserfriend FAQ on apps, bot detection, captchas and privacy" },
};

const docsPage = (path) => pages().find((page) => page.url === path);

// A page's title and description, for search results.
export function meta(path) {
  const page = docsPage(path);
  const written = META[path] ?? {};

  return {
    title: written.title ?? `${page.name} · browserfriend docs`,
    description: written.description ?? page?.description,
  };
}

// The words on a page's link-preview card (og.mjs draws it): a kicker, a title with an optional ending
// set in italics, and the description. The alt text says what the card shows.
export function card(path) {
  const { description } = meta(path);

  if (path === "/") {
    const title = "Give your agent a browser it uses";
    const emphasis = "like a person.";

    return {
      kicker: "For Claude Code, Codex, Cursor and any MCP client",
      title,
      emphasis,
      description,
      alt: `browserfriend, the open-source browser MCP server: ${title} ${emphasis} ${description}`,
    };
  }

  const { name } = docsPage(path);

  return {
    kicker: "Docs",
    title: name,
    emphasis: "",
    description,
    alt: `browserfriend docs: ${name}. ${description}`,
  };
}

// The card's image file: /og/home.png for /, /og/docs-usage.png for /docs/usage.
export function cardFile(path) {
  const name = path === "/" ? "home" : path.slice(1).replaceAll("/", "-");

  return `/og/${name}.png`;
}
