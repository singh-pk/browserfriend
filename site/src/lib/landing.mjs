// What the home page says, read from the repository: README.md for the words, detect/results/ for the
// bot-detection results, plugin/release.json for the version. Each reader fails loudly if the file no longer
// has the shape it expects, so a change to the README can't silently drop something from the site.
import { linkTarget, list, read } from "./repo.mjs";

const README = read("README.md");

function section(title) {
  const m = README.match(new RegExp(`^## ${title}\\n([\\s\\S]*?)(?=^## |(?![\\s\\S]))`, "m"));
  if (!m) throw new Error(`README.md has no "## ${title}" section`);
  return m[1];
}

// Inline Markdown to HTML: links (resolved for the site), bold, italics and code. Nothing else is expected.
export function inline(md, from = "README.md") {
  const esc = md.replace(/&/g, "&amp;").replace(/</g, "&lt;");
  return esc
    .replace(/`([^`]+)`/g, "<code>$1</code>")
    .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
    .replace(/\*([^*]+)\*/g, "<em>$1</em>")
    .replace(
      /\[([^\]]+)\]\(([^)]+)\)/g,
      (_, text, href) => `<a href="${linkTarget(href, from)}">${text}</a>`,
    );
}
const noEmoji = (s) => s.replace(/^\p{Extended_Pictographic}️?\s*/u, "");

// The bold sentence under the title, and the line of clients after it.
export const tagline =
  README.match(/^# browserfriend\n\n\*\*(.+)\*\*\n\n(.+)\n/m)?.slice(1) ??
  (() => {
    throw new Error("README.md: no tagline under the title");
  })();

// "Why browserfriend": [title, text] for each point.
export const why = [...section("Why browserfriend").matchAll(/^- (.+?)\*\*(.+?)\*\* (.+)$/gm)].map(
  ([, , title, text]) => [title.replace(/\.$/, ""), inline(text)],
);
if (why.length < 4) throw new Error("README.md: Why browserfriend lists fewer than 4 points");

// "Use cases": [title, text] for each row.
export const useCases = [...section("Use cases").matchAll(/^\| (.+?) \| (.+?) \|$/gm)]
  .slice(1)
  .map(([, a, b]) => [noEmoji(a).replace(/\*\*/g, ""), inline(b)]);

// "Install": the note above the commands, each client's commands, and the line after them.
const install = section("Install");
export const needs = install.trim().split("\n")[0];
export const clients = [...install.matchAll(/^\*\*(.+?)\*\*\n\n```(\w+)\n([\s\S]*?)```/gm)].map(
  ([, name, lang, code]) => ({ name, lang, code: code.trimEnd() }),
);
if (clients.length < 3) throw new Error("README.md: Install has fewer than 3 clients");
export const firstAsk = inline(install.match(/^Then ask your agent: (.+)$/m)?.[1] ?? "");

// "How it compares": the table, as rows of cells, and the tokens each server used per task.
export const compare = [...section("How it compares").matchAll(/^\|(.+)\|$/gm)]
  .map((m) => m[1].split("|").map((c) => c.trim()))
  .filter((r) => !/^:?-+:?$/.test(r[1]));
export const compareIntro = inline(section("How it compares").trim().split("\n")[0]);
const tokenRow =
  compare.find((r) => r[0] === "Input tokens per task") ??
  (() => {
    throw new Error("README.md: no Input tokens per task row");
  })();
export const tokens = compare[0]
  .slice(1)
  .map((name, i) => ({ name, k: parseFloat(tokenRow[i + 1].replace(/\*/g, "")) }));

// The bot-detection results: one file per site in detect/results/.
export const detect = list("detect/results")
  .filter((f) => f.endsWith(".json"))
  .map((f) => {
    const r = JSON.parse(read(`detect/results/${f}`));
    for (const k of ["name", "url", "verdict", "summary", "when", "browser"])
      if (!(k in r)) throw new Error(`detect/results/${f} has no ${k}`);
    return { ...r, file: f, date: r.when.slice(0, 10), chrome: r.browser.split(".")[0] };
  })
  .sort((a, b) => a.name.localeCompare(b.name));
export const humans = detect.filter((r) => r.verdict === "human").length;
export const lastRun = detect
  .map((r) => r.date)
  .sort()
  .at(-1);

export const release = JSON.parse(read("plugin/release.json")).version;
