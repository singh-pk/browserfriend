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

// "Why browserfriend": a title, text and links for each point. Each point ends with its links in brackets,
// as in "… rhythm ([how](docs/how-it-works.md#human-input))."; the tile shows them on a line of their own.
export const reasons = [...section("Why browserfriend").matchAll(/^- (.+?)\*\*(.+?)\*\* (.+)$/gm)].map(
  ([, , title, text]) => {
    const [, body, links] =
      text.match(/^(.+) \(((?:\[[^\]]+\]\([^)]+\)(?:, )?)+)\)\.$/) ??
      fail(`Why browserfriend: "${title}" does not end with its links in brackets`);

    return {
      title: title.replace(/\.$/, ""),
      html: inlineMarkdown(`${body}.`),
      links: [...links.matchAll(/\[([^\]]+)\]\(([^)]+)\)/g)].map(([link]) => inlineMarkdown(link)),
    };
  },
);

if (reasons.length < 4) fail("Why browserfriend lists fewer than 4 points");

// "Use cases": a title and text for each row.
export const useCases = tableRows(section("Use cases"))
  .slice(1)
  .map(([title, text]) => ({ title: withoutEmoji(title).replaceAll("**", ""), html: inlineMarkdown(text) }));

// "Install": what it needs, each app's way in, and the first thing to ask.
const install = section("Install");

export const requirements = install.trim().split("\n")[0];

// What it needs, as short pieces: the browsers, Node, the systems.
const [, browsers, runtime, systems] =
  requirements.match(/^Needs (.+), and (.+)\. Runs on (.+)\.$/) ??
  fail('Install\'s first line is not "Needs <browsers>, and <runtime>. Runs on <systems>."');

export const needs = [browsers, runtime, systems];

// The commands end where the first request to try begins.
const apps = install.split(/^Then ask your agent: /m)[0];

// Each app: its bold name, its code block, and the Markdown around it (a line before, notes after).
export const clients = apps
  .split(/^\*\*(.+)\*\*$/m)
  .slice(1)
  .reduce((pairs, part, i, parts) => (i % 2 ? pairs : [...pairs, [part, parts[i + 1]]]), [])
  .map(([name, body]) => {
    const [, lead, language, code, note] =
      body.match(/^([\s\S]*?)```(\w+)\n([\s\S]*?)```([\s\S]*)$/) ??
      fail(`Install: "${name}" has no code block`);

    return {
      name,
      language,
      code: code.trimEnd(),
      lead: lead.trim(),
      note: note.trim(),
      link: installLink(name, language, code),
    };
  });

if (clients.length < 5) fail("Install has fewer than 5 apps");

if (!/^npx browserfriend setup$/m.test(clients[0].code))
  fail("Install's first app is not npx browserfriend setup");

// Cursor and VS Code open an install link with the server filled in. GitHub drops links in those apps'
// own schemes, so the README can't hold them: each is made here from the README's JSON, so it can't drift.
function installLink(name, language, code) {
  if (language !== "json" || !["Cursor", "VS Code"].includes(name)) return undefined;

  const servers = Object.values(JSON.parse(code))[0];
  const server = servers.browserfriend ?? fail(`Install: ${name}'s JSON has no browserfriend entry`);

  if (name === "Cursor") {
    const config = encodeURIComponent(Buffer.from(JSON.stringify(server)).toString("base64"));

    return {
      label: "Add to Cursor",
      href: `cursor://anysphere.cursor-deeplink/mcp/install?name=browserfriend&config=${config}`,
    };
  }

  const config = encodeURIComponent(JSON.stringify({ name: "browserfriend", type: "stdio", ...server }));

  return { label: "Install in VS Code", href: `vscode:mcp/install?${config}` };
}

// The first request to try, without the README's italics and quotes, as it would be typed.
export const firstAsk =
  install.match(/^Then ask your agent: \*"(.+)"\*$/m)?.[1] ??
  fail('Install has no "Then ask your agent: *"…"*"');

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
