#!/usr/bin/env node
// Checks the built site (_site/, from npm run build) before it is published:
//
//   npm run check
//
//   1. Boundaries: the npm package and the Go module leave the website out, and the plugin's icon is the
//      brand's (the plugin installs by cloning the repository, so the site must stay small sources).
//   2. Brand: the header logo (src/components/Logo.astro) draws assets/brand/logo.svg.
//   3. Every page, in Chrome at 320 and 1280 px wide, served with the site's own _headers (so the Content
//      Security Policy applies): no console errors or failed requests, nothing wider than the screen, and
//      no accessibility violations (axe-core).
//   4. Every link inside the site resolves, #anchors included; llms.txt and the Markdown pages too.
//   5. Search and answer engines: a title, a description, a canonical address, one h1, a link-preview card,
//      valid structured data and a Markdown copy on every page; every page in the sitemap.
//   6. Search finds the docs.
//   7. Size: what each page needs before it shows, compressed, stays within its budget.
//
// Needs Chrome (or set CHROME=/path/to/chrome). Exits 1 on any failure.
import { execFileSync, spawn } from "node:child_process";
import { createServer } from "node:http";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { extname, join, normalize } from "node:path";
import { gzipSync } from "node:zlib";
import { createRequire } from "node:module";
import { chrome as findChrome } from "../assets/brand/render.mjs";
import { ROOT, SITE } from "./src/lib/repo.mjs";

const OUT = join(ROOT, "_site");
const BUDGET = { "/": 90, other: 60 }; // KB, gzip: the HTML with its CSS, the script and the preloaded fonts
const fails = [];
const fail = (where, msg) => fails.push(`${where}: ${msg}`);
const read = f => readFileSync(join(OUT, f), "utf8");
if (!existsSync(join(OUT, "index.html"))) { console.error("No _site/: run npm run build first."); process.exit(2); }

/* ---------- 1. Boundaries ---------- */

const packed = JSON.parse(execFileSync("npm", ["pack", "--dry-run", "--json", "--ignore-scripts"], { cwd: ROOT, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }))[0].files.map(f => f.path);
for (const f of packed) if (/^(site|_site|assets)\//.test(f)) fail("npm package", `includes ${f}`);
if (!readFileSync(join(ROOT, "site/go.mod"), "utf8").includes("module ")) fail("site/go.mod", "missing: the Go module would include the website");
if (!readFileSync(join(ROOT, "plugin/assets/icon.png")).equals(readFileSync(join(ROOT, "assets/brand/icon-512.png")))) fail("plugin/assets/icon.png", "differs from assets/brand/icon-512.png (node assets/brand/render.mjs)");

/* ---------- 2. Brand ---------- */

const shapes = svg => svg.match(/<svg[^>]*>([\s\S]*)<\/svg>/)[1].trim();
const logo = shapes(readFileSync(join(ROOT, "assets/brand/logo.svg"), "utf8"));
const header = shapes(readFileSync("src/components/Logo.astro", "utf8")).replaceAll("var(--accent)", "#2338b8").replaceAll("var(--accent-edge)", "#0b1252").replaceAll("var(--edge)", "#0d1230");
if (logo !== header) fail("Logo.astro", "doesn't draw assets/brand/logo.svg");

/* ---------- A static server, as Cloudflare Pages serves _site/ ---------- */

// _headers: each block is a path pattern and its headers.
const rules = read("_headers").split(/\n(?=\S)/).filter(b => !b.startsWith("#") && b.trim()).map(b => {
  const [pattern, ...lines] = b.trim().split("\n");
  const re = new RegExp("^" + pattern.trim().replace(/[.+?^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*") + "$");
  return [re, lines.map(l => l.trim().split(/:\s(.*)/s).slice(0, 2))];
});
const TYPES = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".json": "application/json", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2",
  ".md": "text/markdown; charset=utf-8", ".txt": "text/plain; charset=utf-8", ".xml": "application/xml", ".css": "text/css", ".wasm": "application/wasm", ".pf_meta": "application/octet-stream" };
function file(path) {
  let p = normalize(decodeURIComponent(path));
  if (p.endsWith("/")) p += "index.html";
  else if (!extname(p)) p += ".html"; // /docs/usage serves docs/usage.html
  const f = join(OUT, p);
  return f.startsWith(OUT) && existsSync(f) && statSync(f).isFile() ? f : null;
}
const server = createServer((req, res) => {
  const path = new URL(req.url, "http://x").pathname;
  const f = file(path);
  const headers = { "content-type": TYPES[extname(f || ".html")] || "application/octet-stream" };
  for (const [re, lines] of rules) if (re.test(path)) for (const [k, v] of lines) if (k !== "Link") headers[k] = v;
  res.writeHead(f ? 200 : 404, headers).end(readFileSync(f || join(OUT, "404.html")));
});
await new Promise(r => server.listen(0, "127.0.0.1", r));
const ORIGIN = `http://127.0.0.1:${server.address().port}`;

/* ---------- Chrome over the DevTools protocol ---------- */

const profile = mkdtempSync(join(tmpdir(), "bf-site-check-"));
const browser = spawn(findChrome(), ["--headless=new", "--disable-gpu", "--no-first-run", "--remote-debugging-port=0", `--user-data-dir=${profile}`, "about:blank"], { stdio: ["ignore", "ignore", "pipe"] });
const wsURL = await new Promise((ok, no) => {
  let buf = "";
  browser.stderr.on("data", d => { buf += d; const m = buf.match(/ws:\/\/\S+/); if (m) ok(m[0]); });
  setTimeout(() => no(new Error("Chrome did not start")), 15000);
});
const ws = new WebSocket(wsURL);
await new Promise(r => ws.onopen = r);
let seq = 0;
const pending = new Map(), listeners = new Set();
ws.onmessage = e => {
  const m = JSON.parse(e.data);
  if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); } else if (m.method) for (const f of listeners) f(m);
};
const send = (method, params = {}, sessionId) => new Promise((ok, no) => {
  const id = ++seq;
  pending.set(id, m => m.error ? no(new Error(`${method}: ${m.error.message}`)) : ok(m.result));
  ws.send(JSON.stringify({ id, method, params, sessionId }));
});

// Opens a page; returns run(fn, ...args) to evaluate in it, the errors seen, and close().
async function open(path, width) {
  const { targetId } = await send("Target.createTarget", { url: "about:blank" });
  const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
  const s = (m, p) => send(m, p, sessionId);
  const errors = [];
  const listen = m => {
    if (m.sessionId !== sessionId) return;
    const p = m.params;
    if (m.method === "Runtime.exceptionThrown") errors.push(p.exceptionDetails.exception?.description || p.exceptionDetails.text);
    if (m.method === "Runtime.consoleAPICalled" && p.type === "error") errors.push(p.args.map(a => a.value ?? a.description).join(" "));
    if (m.method === "Log.entryAdded" && p.entry.level === "error") errors.push(`${p.entry.text} ${p.entry.url || ""}`.trim());
    if (m.method === "Network.responseReceived" && p.response.status >= 400 && !(path === "/404" && p.type === "Document")) errors.push(`HTTP ${p.response.status} ${p.response.url}`);
  };
  listeners.add(listen);
  await Promise.all([s("Runtime.enable"), s("Page.enable"), s("Log.enable"), s("Network.enable")]);
  await s("Emulation.setDeviceMetricsOverride", { width, height: 900, deviceScaleFactor: 1, mobile: width < 600 });
  // Reduced motion: axe then sees every element settled, not mid-fade.
  await s("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  const loaded = new Promise(r => listeners.add(m => m.sessionId === sessionId && m.method === "Page.loadEventFired" && r()));
  await s("Page.navigate", { url: ORIGIN + path });
  await loaded;
  await new Promise(r => setTimeout(r, 300));
  const run = async (fn, ...args) => {
    const r = await s("Runtime.evaluate", { expression: `(${fn})(...${JSON.stringify(args)})`, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) throw new Error(`${path}: ${r.exceptionDetails.exception?.description || r.exceptionDetails.text}`);
    return r.result.value;
  };
  return { run, s, errors, close: () => { listeners.delete(listen); return send("Target.closeTarget", { targetId }); } };
}

/* ---------- 3–5. Every page ---------- */

const sitemap = [...read("sitemap.xml").matchAll(/<loc>([^<]+)<\/loc>/g)].map(m => m[1].slice(SITE.length) || "/");
const AXE = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const links = new Map(); // link -> the page it was found on
const ids = new Map(); // page -> its ids

for (const path of [...sitemap, "/404"]) {
  for (const width of [320, 1280]) {
    const page = await open(path, width);
    const where = `${path} at ${width}px`;
    const wide = await page.run(() => [...document.querySelectorAll("body *")].filter(e => e.getBoundingClientRect().right > innerWidth + 1 && !e.closest("pre, .table, .search")).slice(0, 3).map(e => e.outerHTML.slice(0, 80)));
    if (await page.run(() => document.documentElement.scrollWidth > innerWidth)) fail(where, `wider than the screen: ${wide.join(" | ")}`);
    if (width === 1280) {
      await page.run(src => { (0, eval)(src); }, AXE);
      const violations = await page.run(async () => (await axe.run(document, { resultTypes: ["violations"] })).violations.map(v => `${v.id} (${v.nodes.length}): ${v.nodes[0].target}`));
      for (const v of violations) fail(where, `accessibility: ${v}`);
      const found = await page.run(() => ({ ids: [...document.querySelectorAll("[id]")].map(e => e.id), links: [...document.querySelectorAll("a[href]")].map(a => a.getAttribute("href")) }));
      ids.set(path, new Set(found.ids));
      for (const l of found.links) if (!links.has(l)) links.set(l, path);
      if (path !== "/404") seo(path);
    }
    for (const e of page.errors) fail(where, e);
    await page.close();
  }
}

// 4. Links inside the site, and the links in the files agents read.
for (const f of ["llms.txt", "llms-full.txt", "index.md", ...sitemap.filter(p => p !== "/").map(p => p.slice(1) + ".md")])
  for (const [, url] of read(f).matchAll(/\]\((https:\/\/browserfriend\.pages\.dev[^)\s]*)\)/g)) if (!links.has(url)) links.set(url, "/" + f);
for (const [href, from] of links) {
  const url = new URL(href, ORIGIN + from);
  if (href.startsWith(SITE)) url.href = ORIGIN + href.slice(SITE.length);
  if (url.origin !== ORIGIN) continue;
  if (!file(url.pathname)) { fail(from, `broken link: ${href}`); continue; }
  const id = decodeURIComponent(url.hash.slice(1));
  const target = url.pathname === "/" ? "/" : url.pathname;
  if (id && !ids.get(target)?.has(id)) fail(from, `no #${id} on ${target}`);
}

// 5. Search and answer engines.
function seo(path) {
  const html = read(path === "/" ? "index.html" : path.slice(1) + ".html");
  const meta = name => html.match(new RegExp(`<meta (?:name|property)="${name}" content="([^"]*)"`))?.[1];
  const title = html.match(/<title>([^<]*)<\/title>/)?.[1] ?? "";
  if (title.length < 10 || title.length > 70) fail(path, `title should be 10–70 characters: "${title}"`);
  const description = meta("description") ?? "";
  if (description.length < 50 || description.length > 260) fail(path, `description should be 50–260 characters (${description.length})`);
  if (html.match(/<link rel="canonical" href="([^"]+)"/)?.[1] !== SITE + (path === "/" ? "/" : path)) fail(path, "canonical address isn't the page's");
  if ((html.match(/<h1[\s>]/g) || []).length !== 1) fail(path, "should have exactly one h1");
  const card = meta("og:image");
  if (!card || !existsSync(join(OUT, card.slice(SITE.length)))) fail(path, `no link-preview card: ${card}`);
  for (const [, json] of html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)) try { JSON.parse(json); } catch { fail(path, "structured data isn't valid JSON"); }
  if (!html.includes('type="application/ld+json"')) fail(path, "no structured data");
  const md = html.match(/<link rel="alternate" type="text\/markdown" href="([^"]+)"/)?.[1];
  if (!md || !file(md)) fail(path, "no Markdown copy");
}

/* ---------- 6. Search ---------- */

{
  const page = await open("/docs", 1280);
  const hits = await page.run(async () => {
    document.querySelector("[data-search]").click();
    await new Promise(r => setTimeout(r, 800));
    const input = document.querySelector("#search input");
    input.value = "captcha";
    input.dispatchEvent(new Event("input"));
    await new Promise(r => setTimeout(r, 1500));
    return [...document.querySelectorAll("#search li a")].map(a => a.getAttribute("href"));
  });
  if (!hits.length) fail("search", 'finds nothing for "captcha"');
  for (const h of hits) if (!file(new URL(h, ORIGIN).pathname)) fail("search", `result links nowhere: ${h}`);
  for (const e of page.errors) fail("search", e);
  await page.close();
}

/* ---------- 7. Size ---------- */

const script = [...read("index.html").matchAll(/<script type="module" src="([^"]+)"/g)].map(m => m[1]);
for (const path of sitemap) {
  const html = read(path === "/" ? "index.html" : path.slice(1) + ".html");
  const files = [...html.matchAll(/<link rel="preload" href="([^"]+)" as="font"/g)].map(m => m[1]).concat(script);
  const kb = (gzipSync(html).length + files.reduce((n, f) => n + gzipSync(readFileSync(join(OUT, f))).length, 0)) / 1024;
  const budget = BUDGET[path] ?? BUDGET.other;
  if (kb > budget) fail(path, `${kb.toFixed(1)} KB before it shows, over its ${budget} KB budget`);
  if (path === "/" || path === "/docs/usage") console.log(`${path}: ${kb.toFixed(1)} KB of ${budget} KB`);
}

ws.close();
browser.kill();
await new Promise(r => browser.once("exit", r));
server.close();
rmSync(profile, { recursive: true, force: true });
if (fails.length) {
  console.error(`${fails.length} problem${fails.length > 1 ? "s" : ""}:\n` + fails.map(f => "  " + f).join("\n"));
  process.exit(1);
}
console.log(`site checked: ${sitemap.length} pages, ${links.size} links`);
