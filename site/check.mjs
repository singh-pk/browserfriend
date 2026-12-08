#!/usr/bin/env node
// Checks the built site (_site/, from npm run build) before it is published:
//
//   npm run check
//
//   1. Boundaries: the npm package and the Go module leave the website out, the plugin's icon is the
//      brand's (the plugin installs by cloning the repository, so the site must stay small sources), and
//      colours are written only in src/styles/tokens.css.
//   2. Every page, in Chrome at 320 and 1280 px wide, served with the site's own _headers (so the Content
//      Security Policy applies): no console errors or failed requests, nothing wider than the screen, and
//      no accessibility violations (axe-core).
//   3. Every link inside the site resolves, #anchors included; llms.txt and the Markdown pages too.
//   4. Search and answer engines: the SEO, GEO and AEO audit (seo-audit.mjs), scored per group.
//   5. Search finds the docs.
//   6. Size: what each page needs before it shows, compressed, stays within its budget.
//
// Needs Chrome (or set CHROME=/path/to/chrome). Exits 1 on any failure.
import { execFileSync, spawn } from "node:child_process";
import { createServer } from "node:http";
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { extname, join, normalize } from "node:path";
import { gzipSync } from "node:zlib";
import { createRequire } from "node:module";
import { chrome as findChrome } from "../assets/brand/render.mjs";
import { SITE } from "./src/lib/config.mjs";
import { ROOT } from "./src/lib/repo.mjs";
import { audit, report } from "./seo-audit.mjs";

const OUT = join(ROOT, "_site");
const BUDGET = { "/": 90, other: 60 }; // KB, gzip: the HTML with its CSS, the script and the preloaded fonts
const failures = [];
const fail = (where, message) => failures.push(`${where}: ${message}`);
const read = (file) => readFileSync(join(OUT, file), "utf8");

if (!existsSync(join(OUT, "index.html"))) {
  console.error("No _site/: run npm run build first.");
  process.exit(2);
}

/* ---------- 1. Boundaries ---------- */

const packOutput = execFileSync("npm", ["pack", "--dry-run", "--json", "--ignore-scripts"], {
  cwd: ROOT,
  encoding: "utf8",
  stdio: ["ignore", "pipe", "ignore"],
});
const packedFiles = JSON.parse(packOutput)[0].files.map((entry) => entry.path);

for (const file of packedFiles) {
  if (/^(site|_site|assets)\//.test(file)) fail("npm package", `includes ${file}`);
}

if (!readFileSync(join(ROOT, "site/go.mod"), "utf8").includes("module ")) {
  fail("site/go.mod", "missing: the Go module would include the website");
}

const pluginIcon = readFileSync(join(ROOT, "plugin/assets/icon.png"));
const brandIcon = readFileSync(join(ROOT, "assets/brand/icon-512.png"));

if (!pluginIcon.equals(brandIcon)) {
  fail("plugin/assets/icon.png", "differs from assets/brand/icon-512.png (node assets/brand/render.mjs)");
}

// Colours are written once, in src/styles/tokens.css; every other stylesheet uses var(--…).
const stylesheets = readdirSync("src/styles", { recursive: true }).filter((name) => name.endsWith(".css"));

for (const stylesheet of stylesheets) {
  if (stylesheet === "tokens.css") continue;

  const css = readFileSync(join("src/styles", stylesheet), "utf8");
  const colour = css.match(/#[0-9a-f]{3,8}\b|\b(?:rgb|hsl)a?\((?!var\()/i);

  if (colour) fail(`src/styles/${stylesheet}`, `writes the colour ${colour[0]}; use a token from tokens.css`);
}

/* ---------- A static server, as Cloudflare Pages serves _site/ ---------- */

// Turns a _headers path pattern, where * matches anything, into a regular expression.
function patternToRegExp(pattern) {
  const escaped = pattern.trim().replace(/[.+?^${}()|[\]\\]/g, "\\$&");

  return new RegExp("^" + escaped.replace(/\*/g, ".*") + "$");
}

// _headers: each block is a path pattern and its headers.
const headerRules = read("_headers")
  .split(/\n(?=\S)/)
  .filter((block) => !block.startsWith("#") && block.trim())
  .map((block) => {
    const [pattern, ...lines] = block.trim().split("\n");
    const headers = lines.map((line) =>
      line
        .trim()
        .split(/:\s(.*)/s)
        .slice(0, 2),
    );

    return [patternToRegExp(pattern), headers];
  });

const TYPES = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript",
  ".json": "application/json",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".woff2": "font/woff2",
  ".md": "text/markdown; charset=utf-8",
  ".txt": "text/plain; charset=utf-8",
  ".xml": "application/xml",
  ".css": "text/css",
  ".wasm": "application/wasm",
  ".pf_meta": "application/octet-stream",
};

// The file in _site/ that a URL path is served from, or null when there is none.
function servedFile(path) {
  let relative = normalize(decodeURIComponent(path));

  if (relative.endsWith("/")) relative += "index.html";
  else if (!extname(relative)) relative += ".html"; // /docs/usage serves docs/usage.html

  const file = join(OUT, relative);
  const exists = file.startsWith(OUT) && existsSync(file) && statSync(file).isFile();

  return exists ? file : null;
}

const server = createServer((request, response) => {
  const path = new URL(request.url, "http://x").pathname;
  const file = servedFile(path);
  const headers = { "content-type": TYPES[extname(file || ".html")] || "application/octet-stream" };

  for (const [pattern, ruleHeaders] of headerRules) {
    if (!pattern.test(path)) continue;

    for (const [name, value] of ruleHeaders) {
      if (name !== "Link") headers[name] = value;
    }
  }

  response.writeHead(file ? 200 : 404, headers).end(readFileSync(file || join(OUT, "404.html")));
});

await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));

const ORIGIN = `http://127.0.0.1:${server.address().port}`;

/* ---------- Chrome over the DevTools protocol ---------- */

const profile = mkdtempSync(join(tmpdir(), "bf-site-check-"));
const browser = spawn(
  findChrome(),
  [
    "--headless=new",
    "--disable-gpu",
    "--no-first-run",
    "--remote-debugging-port=0",
    `--user-data-dir=${profile}`,
    "about:blank",
  ],
  { stdio: ["ignore", "ignore", "pipe"] },
);

// Chrome prints the address of its DevTools socket on stderr once it is ready.
const socketUrl = await new Promise((resolve, reject) => {
  let stderr = "";

  browser.stderr.on("data", (chunk) => {
    stderr += chunk;

    const match = stderr.match(/ws:\/\/\S+/);

    if (match) resolve(match[0]);
  });
  setTimeout(() => reject(new Error("Chrome did not start")), 15000);
});
const socket = new WebSocket(socketUrl);

await new Promise((resolve) => socket.addEventListener("open", resolve, { once: true }));

let lastId = 0;
const pending = new Map(); // command id -> the callback waiting for its reply
const listeners = new Set(); // callbacks that see every event

socket.addEventListener("message", (event) => {
  const message = JSON.parse(event.data);

  if (message.id && pending.has(message.id)) {
    pending.get(message.id)(message);
    pending.delete(message.id);
  } else if (message.method) {
    for (const listener of listeners) listener(message);
  }
});

const send = (method, params = {}, sessionId) =>
  new Promise((resolve, reject) => {
    const id = ++lastId;

    pending.set(id, (message) => {
      if (message.error) reject(new Error(`${method}: ${message.error.message}`));
      else resolve(message.result);
    });
    socket.send(JSON.stringify({ id, method, params, sessionId }));
  });

// Cloudflare Web Analytics' beacon loads (the Content Security Policy must allow it), but its report from
// this local server can only fail, so that one request is not an error here.
const analyticsReport = (text) => text?.includes("https://cloudflareinsights.com/cdn-cgi/rum");

// Opens a page; returns run(pageFunction, ...args) and evaluate(expression) to run code in it, the errors seen,
// and close().
async function open(path, width) {
  const { targetId } = await send("Target.createTarget", { url: "about:blank" });
  const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
  const sendToPage = (method, params) => send(method, params, sessionId);
  const errors = [];

  const listen = (message) => {
    if (message.sessionId !== sessionId) return;

    const { method, params } = message;

    if (method === "Runtime.exceptionThrown") {
      errors.push(params.exceptionDetails.exception?.description || params.exceptionDetails.text);
    }

    if (method === "Runtime.consoleAPICalled" && params.type === "error") {
      errors.push(params.args.map((argument) => argument.value ?? argument.description).join(" "));
    }

    if (
      method === "Log.entryAdded" &&
      params.entry.level === "error" &&
      !analyticsReport(`${params.entry.text} ${params.entry.url}`)
    ) {
      errors.push(`${params.entry.text} ${params.entry.url || ""}`.trim());
    }

    if (method === "Network.responseReceived" && params.response.status >= 400) {
      // The 404 page is meant to answer 404.
      const expected404 = path === "/404" && params.type === "Document";

      if (!expected404 && !analyticsReport(params.response.url))
        errors.push(`HTTP ${params.response.status} ${params.response.url}`);
    }
  };

  listeners.add(listen);
  await Promise.all([
    sendToPage("Runtime.enable"),
    sendToPage("Page.enable"),
    sendToPage("Log.enable"),
    sendToPage("Network.enable"),
  ]);
  await sendToPage("Emulation.setDeviceMetricsOverride", {
    width,
    height: 900,
    deviceScaleFactor: 1,
    mobile: width < 600,
  });
  // Reduced motion: axe then sees every element settled, not mid-fade.
  await sendToPage("Emulation.setEmulatedMedia", {
    features: [{ name: "prefers-reduced-motion", value: "reduce" }],
  });

  const loaded = new Promise((resolve) =>
    listeners.add((message) => {
      if (message.sessionId === sessionId && message.method === "Page.loadEventFired") resolve();
    }),
  );

  await sendToPage("Page.navigate", { url: ORIGIN + path });
  await loaded;
  await new Promise((resolve) => setTimeout(resolve, 300));

  const evaluate = async (expression) => {
    const result = await sendToPage("Runtime.evaluate", {
      expression,
      awaitPromise: true,
      returnByValue: true,
    });

    if (result.exceptionDetails) {
      const details = result.exceptionDetails;

      throw new Error(`${path}: ${details.exception?.description || details.text}`);
    }

    return result.result.value;
  };

  const run = (pageFunction, ...args) => evaluate(`(${pageFunction})(...${JSON.stringify(args)})`);

  return {
    run,
    evaluate,
    errors,
    close: () => {
      listeners.delete(listen);

      return send("Target.closeTarget", { targetId });
    },
  };
}

/* ---------- 2. Every page ---------- */

const sitemap = [...read("sitemap.xml").matchAll(/<loc>([^<]+)<\/loc>/g)].map(
  (match) => match[1].slice(SITE.length) || "/",
);
const AXE = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const links = new Map(); // link -> the page it was found on
const ids = new Map(); // page -> its ids

for (const path of [...sitemap, "/404"]) {
  for (const width of [320, 1280]) {
    const page = await open(path, width);
    const where = `${path} at ${width}px`;
    const tooWide = await page.run(() => document.documentElement.scrollWidth > innerWidth);

    if (tooWide) {
      const widest = await page.run(() =>
        [...document.querySelectorAll("body *")]
          .filter(
            (element) =>
              element.getBoundingClientRect().right > innerWidth + 1 &&
              !element.closest("pre, .table, .search"),
          )
          .slice(0, 3)
          .map((element) => element.outerHTML.slice(0, 80)),
      );

      fail(where, `wider than the screen: ${widest.join(" | ")}`);
    }

    if (width === 1280) {
      await page.evaluate(AXE);

      const violations = await page.run(async () => {
        const results = await axe.run(document, { resultTypes: ["violations"] });

        return results.violations.map(
          (violation) => `${violation.id} (${violation.nodes.length}): ${violation.nodes[0].target}`,
        );
      });

      for (const violation of violations) fail(where, `accessibility: ${violation}`);

      const found = await page.run(() => ({
        ids: [...document.querySelectorAll("[id]")].map((element) => element.id),
        links: [...document.querySelectorAll("a[href]")].map((anchor) => anchor.getAttribute("href")),
      }));

      ids.set(path, new Set(found.ids));

      for (const link of found.links) {
        if (!links.has(link)) links.set(link, path);
      }
    }

    for (const error of page.errors) fail(where, error);
    await page.close();
  }
}

/* ---------- 3. Links ---------- */

// Links inside the site, and the links in the files agents read.
const agentFiles = [
  "llms.txt",
  "llms-full.txt",
  "index.md",
  ...sitemap.filter((path) => path !== "/").map((path) => path.slice(1) + ".md"),
];

for (const file of agentFiles) {
  for (const [, url] of read(file).matchAll(/\]\((https:\/\/browserfriend\.pages\.dev[^)\s]*)\)/g)) {
    if (!links.has(url)) links.set(url, "/" + file);
  }
}

for (const [href, from] of links) {
  const url = new URL(href, ORIGIN + from);

  if (href.startsWith(SITE)) url.href = ORIGIN + href.slice(SITE.length);
  if (url.origin !== ORIGIN) continue;

  if (!servedFile(url.pathname)) {
    fail(from, `broken link: ${href}`);
    continue;
  }

  const id = decodeURIComponent(url.hash.slice(1));

  if (id && !ids.get(url.pathname)?.has(id)) fail(from, `no #${id} on ${url.pathname}`);
}

/* ---------- 4. Search and answer engines ---------- */

const scored = audit(OUT);

for (const result of scored) {
  if (!result.ok)
    fail(`seo-audit ${result.group}`, result.name + (result.detail ? ` (${result.detail})` : ""));
}

console.log(`search and answer engines: ${report(scored)}`);

/* ---------- 5. Search ---------- */

{
  const page = await open("/docs", 1280);
  const hits = await page.run(async () => {
    document.querySelector("[data-search]").click();
    await new Promise((resolve) => setTimeout(resolve, 800));

    const input = document.querySelector("#search input");

    input.value = "captcha";
    input.dispatchEvent(new Event("input"));
    await new Promise((resolve) => setTimeout(resolve, 1500));

    return [...document.querySelectorAll("#search li a")].map((anchor) => anchor.getAttribute("href"));
  });

  if (!hits.length) fail("search", 'finds nothing for "captcha"');

  for (const hit of hits) {
    if (!servedFile(new URL(hit, ORIGIN).pathname)) fail("search", `result links nowhere: ${hit}`);
  }

  for (const error of page.errors) fail("search", error);
  await page.close();
}

/* ---------- 6. Size ---------- */

const scripts = [...read("index.html").matchAll(/<script type="module" src="([^"]+)"/g)].map(
  (match) => match[1],
);
const gzippedSize = (content) => gzipSync(content).length;

for (const path of sitemap) {
  const html = read(path === "/" ? "index.html" : path.slice(1) + ".html");
  const fonts = [...html.matchAll(/<link rel="preload" href="([^"]+)" as="font"/g)].map((match) => match[1]);
  const assetBytes = [...fonts, ...scripts].reduce(
    (total, file) => total + gzippedSize(readFileSync(join(OUT, file))),
    0,
  );
  const kilobytes = (gzippedSize(html) + assetBytes) / 1024;
  const budget = BUDGET[path] ?? BUDGET.other;

  if (kilobytes > budget) {
    fail(path, `${kilobytes.toFixed(1)} KB before it shows, over its ${budget} KB budget`);
  }

  if (path === "/" || path === "/docs/usage") {
    console.log(`${path}: ${kilobytes.toFixed(1)} KB of ${budget} KB`);
  }
}

socket.close();
browser.kill();
await new Promise((resolve) => browser.once("exit", resolve));
server.close();
rmSync(profile, { recursive: true, force: true });

if (failures.length) {
  const plural = failures.length > 1 ? "s" : "";
  const list = failures.map((failure) => "  " + failure).join("\n");

  console.error(`${failures.length} problem${plural}:\n` + list);
  process.exit(1);
}

console.log(`site checked: ${sitemap.length} pages, ${links.size} links`);
