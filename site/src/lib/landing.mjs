// What the home page says, read from the repository: README.md for the words, docs/comparison.md for every
// tool in the benchmark, detect/results/ for the bot-detection and real-site results, plugin/release.json
// for the version. Each reader fails loudly if the file no longer has the shape it expects, so a change to
// the README can't silently drop something from the site.
import { inlineMarkdown } from "./markdown.mjs";
import { list, read } from "./repo.mjs";

const README = read("README.md");

function fail(problem) {
  throw new Error(`README.md: ${problem}`);
}

// The text of a "## Title" section, up to the next one.
function section(title) {
  const match = README.match(new RegExp(`^## ${title}\\n([\\s\\S]*?)(?=^## |(?![\\s\\S]))`, "m"));

  return match ? match[1] : fail(`no "## ${title}" section`);
}

// The rows of a section's table, as cells, without the header's divider row.
function tableRows(markdown) {
  const rows = [...markdown.matchAll(/^\|(.+)\|$/gm)].map((row) =>
    row[1].split("|").map((cell) => cell.trim()),
  );

  return rows.filter((cells) => !/^:?-+:?$/.test(cells[1]));
}

const withoutEmoji = (text) => text.replace(/^\p{Extended_Pictographic}️?\s*/u, "");

// The bold sentence under the title, and the line of apps after it.
const [, sentence, worksWith] =
  README.match(/^# browserfriend\n\n\*\*(.+)\*\*\n\n(.+)\n/m) ?? fail("no tagline");

export const tagline = { sentence, worksWith };

// "Why browserfriend": a title and text for each point.
export const reasons = [...section("Why browserfriend").matchAll(/^- (.+?)\*\*(.+?)\*\* (.+)$/gm)].map(
  ([, , title, text]) => ({ title: title.replace(/\.$/, ""), html: inlineMarkdown(text) }),
);

if (reasons.length < 4) fail("Why browserfriend lists fewer than 4 points");

// "Use cases": a title and text for each row.
export const useCases = tableRows(section("Use cases"))
  .slice(1)
  .map(([title, text]) => ({ title: withoutEmoji(title).replaceAll("**", ""), html: inlineMarkdown(text) }));

// "Install": what it needs, each app's commands, and the first thing to ask.
const install = section("Install");

export const requirements = install.trim().split("\n")[0];

export const clients = [...install.matchAll(/^\*\*(.+?)\*\*\n\n```(\w+)\n([\s\S]*?)```/gm)].map(
  ([, name, language, code]) => ({ name, language, code: code.trimEnd() }),
);

if (clients.length < 3) fail("Install has fewer than 3 apps");

// The one-line way to set up every client at once, from the paragraph under the commands.
export const setupAll =
  install.match(/(Or let it set itself up in [^:]+: `[^`]+`)\./)?.[1] ??
  fail("Install does not show the command that sets up every client");

// The note under the JSON that some clients name its key differently.
export const keyNote =
  install.match(/^(Some clients name the key differently[^.]*\.)/m)?.[1] ??
  fail("Install does not say which clients name the key differently");

export const firstAsk = inlineMarkdown(install.match(/^Then ask your agent: (.+)$/m)?.[1] ?? "");

// "How it compares": its first line, and the table as rows of cells (the first row names the servers).
const compareSection = section("How it compares");

export const comparison = {
  intro: inlineMarkdown(compareSection.trim().split("\n")[0]),
  rows: tableRows(compareSection),
};

// Thousands of input tokens per task, for each server in the table.
const tokenRow =
  comparison.rows.find((cells) => cells[0] === "Input tokens per task") ?? fail("no token row");

export const tokens = comparison.rows[0].slice(1).map((name, i) => ({
  name,
  thousands: parseFloat(tokenRow[i + 1].replaceAll("*", "")),
}));

// Every tool in the benchmark, from docs/comparison.md's table beside the browser CLIs and browser-use,
// browserfriend first: its name without the version, tasks correct, thousands of input tokens per task,
// and how many times browserfriend's tokens that is, worked out from the unrounded counts.
const COMPARISON = read("docs/comparison.md");

function failComparison(problem) {
  throw new Error(`docs/comparison.md: ${problem}`);
}

const everyTool =
  COMPARISON.match(/^## Against browser CLIs and browser-use\n([\s\S]*?)(?=^## )/m)?.[1] ??
  failComparison('no "## Against browser CLIs and browser-use" section');

export const allTools = tableRows(everyTool)
  .slice(1)
  .map(([name, correct, tokensPerTask]) => ({
    name: name.replaceAll("*", "").replace(/ \d+(\.\d+)+$/, ""),
    correct,
    exact: parseFloat(tokensPerTask.replace(/[*,]/g, "")),
  }))
  .map((tool, _, tools) => ({
    name: tool.name,
    correct: tool.correct,
    thousands: Math.round(tool.exact / 100) / 10,
    timesMore: (tool.exact / tools[0].exact).toFixed(1),
  }));

if (allTools.length < 4 || allTools[0].name !== "browserfriend")
  failComparison("the table of every tool does not start with browserfriend");

// The biggest saving the tagline names, against an MCP server (the chart's CLIs may differ by more).
export const biggestSaving = {
  server: "Chrome DevTools MCP",
  times:
    sentence.match(/([\d.]+)× fewer than Chrome DevTools MCP/)?.[1] ??
    fail("no saving against Chrome DevTools MCP"),
};

// "Bot detection": how each site is run, the sentence before the link to the docs.
export const detectIntro =
  section("Bot detection").match(/(Each site [^(]+?) \(\[/)?.[1] ??
  fail("Bot detection does not say how each site is run");

// The bot-detection results: one file per site in detect/results/, by name.
const REQUIRED = ["name", "url", "verdict", "summary", "when", "browser"];

export const detectResults = list("detect/results")
  .filter((file) => file.endsWith(".json"))
  .map((file) => {
    const result = JSON.parse(read(`detect/results/${file}`));
    const missing = REQUIRED.find((key) => !(key in result));

    if (missing) throw new Error(`detect/results/${file} has no ${missing}`);

    return { ...result, file, date: result.when.slice(0, 10), chrome: result.browser.split(".")[0] };
  })
  .toSorted((first, second) => first.name.localeCompare(second.name));

export const humanVerdicts = detectResults.filter((result) => result.verdict === "human").length;

export const lastRun = detectResults
  .map((result) => result.date)
  .toSorted()
  .at(-1);

export const release = JSON.parse(read("plugin/release.json")).version;

// Stealth Bench V2 on real sites: browserfriend only looking, a plain Chrome on the same network at the same
// moment, and browserfriend clicking a captcha's checkbox as the agent does by default.
function access(file) {
  const result = JSON.parse(read(`detect/results/access/${file}`));
  const missing = ["set", "attempts", "pass_pct", "when", "network"].find((key) => !(key in result));

  if (missing) throw new Error(`detect/results/access/${file} has no ${missing}`);

  return result;
}

const watching = access("stealthbench.json");
const clicking = access("stealthbench-agent.json");

if (!watching.plain)
  throw new Error("detect/results/access/stealthbench.json has no plain Chrome comparison");

export const realSites = {
  sites: watching.attempts / watching.repetitions,
  network: watching.network,
  date: [watching.when, clicking.when].toSorted().at(-1).slice(0, 10),
  bars: [
    { name: "browserfriend, clicking a captcha's checkbox", pct: clicking.pass_pct, us: true },
    { name: "browserfriend, only looking", pct: watching.pass_pct },
    { name: "A plain Chrome, same network", pct: watching.plain.pass_pct },
  ],
};
