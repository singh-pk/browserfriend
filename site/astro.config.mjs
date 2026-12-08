import { defineConfig, fontProviders } from "astro/config";
import { SITE } from "./src/lib/repo.mjs";
import { postBuild } from "./postbuild.mjs";

// The fonts in src/fonts/, served from /_astro/fonts/ under names made from their contents. "block": text
// waits for its font (preloaded, so a moment) rather than flashing a system font; past about 3 s a system
// font sized to the same metrics takes over, so nothing moves.
const font = (name, cssVariable, file, variant, fallbacks) => ({
  provider: fontProviders.local(),
  name,
  cssVariable,
  fallbacks,
  display: "block",
  options: {
    variants: [{ src: [`./src/fonts/${file}.woff2`], weight: "100 900", style: "normal", ...variant }],
  },
});

// Code in the docs, in the site's colours: cobalt for the language's own words, a deep lilac for strings,
// grey for comments. See DESIGN.md.
const theme = {
  name: "browserfriend",
  type: "light",
  colors: { "editor.background": "#ffffff", "editor.foreground": "#0d1230" },
  tokenColors: [
    {
      scope: ["comment", "punctuation.definition.comment"],
      settings: { foreground: "#63687f", fontStyle: "italic" },
    },
    {
      scope: ["keyword", "storage", "constant.language", "support.type.property-name", "entity.name.tag"],
      settings: { foreground: "#1d3fd6" },
    },
    { scope: ["string", "string.quoted", "markup.inline.raw"], settings: { foreground: "#9a2a52" } },
    { scope: ["constant.numeric", "constant.other"], settings: { foreground: "#1d3fd6" } },
    {
      scope: ["entity.name.function", "support.function", "variable.function"],
      settings: { foreground: "#0d1230", fontStyle: "bold" },
    },
  ],
};

// Plain HTML pages with their CSS inlined (/docs/usage is docs/usage.html), built into _site/ at the
// repository root, which Cloudflare Pages serves. Not dist/: the release task empties dist/.
export default defineConfig({
  site: SITE,
  outDir: "../_site",
  trailingSlash: "never",
  build: { format: "file", inlineStylesheets: "always" },
  devToolbar: { enabled: false },
  // The brand files are read from assets/brand/ at the repository root.
  vite: { server: { fs: { allow: [".."] } }, build: { assetsInlineLimit: 0, cssTarget: "safari16.4" } },
  markdown: { syntaxHighlight: { type: "shiki", excludeLangs: ["mermaid"] }, shikiConfig: { theme } },
  integrations: [postBuild()],
  fonts: [
    font("Geist", "--font-geist", "geist", {}, ["system-ui", "-apple-system", "Segoe UI", "sans-serif"]),
    font("Geist Mono", "--font-mono", "geist-mono", {}, ["ui-monospace", "SF Mono", "Menlo", "monospace"]),
    font("Source Serif 4", "--font-serif", "source-serif-4-italic", { weight: "400", style: "italic" }, [
      "Georgia",
      "Times New Roman",
      "serif",
    ]),
  ],
});
