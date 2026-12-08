import { defineConfig, fontProviders } from "astro/config";
import { postBuild } from "./postbuild.mjs";
import { SITE } from "./src/lib/config.mjs";
import { color } from "./src/lib/tokens.mjs";

// A font in src/fonts/, served from /_astro/fonts/ under a name made from its contents. "block": text waits
// for its font (preloaded, so a moment) rather than flashing a system font; past about 3 s a system font
// sized to the same metrics takes over, so nothing moves.
function localFont({ name, cssVariable, file, fallbacks, weight = "100 900", style = "normal" }) {
  return {
    provider: fontProviders.local(),
    name,
    cssVariable,
    fallbacks,
    display: "block",
    options: { variants: [{ src: [`./src/fonts/${file}.woff2`], weight, style }] },
  };
}

// Code in the docs, in the site's colours: cobalt for the language's own words and numbers, berry ink for
// strings, grey for comments. See DESIGN.md.
const codeTheme = {
  name: "browserfriend",
  type: "light",
  colors: { "editor.background": color("surface"), "editor.foreground": color("ink") },
  tokenColors: [
    {
      scope: ["comment", "punctuation.definition.comment"],
      settings: { foreground: color("ink3"), fontStyle: "italic" },
    },
    {
      scope: ["keyword", "storage", "constant.language", "support.type.property-name", "entity.name.tag"],
      settings: { foreground: color("accent-2") },
    },
    { scope: ["string", "string.quoted", "markup.inline.raw"], settings: { foreground: color("you-ink") } },
    { scope: ["constant.numeric", "constant.other"], settings: { foreground: color("accent-2") } },
    {
      scope: ["entity.name.function", "support.function", "variable.function"],
      settings: { foreground: color("ink"), fontStyle: "bold" },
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
  vite: {
    // The brand files are read from assets/brand/ at the repository root.
    server: { fs: { allow: [".."] } },
    build: { assetsInlineLimit: 0, cssTarget: "safari16.4" },
  },
  markdown: {
    syntaxHighlight: { type: "shiki", excludeLangs: ["mermaid"] },
    shikiConfig: { theme: codeTheme },
  },
  integrations: [postBuild()],
  fonts: [
    localFont({
      name: "Geist",
      cssVariable: "--font-geist",
      file: "geist",
      fallbacks: ["system-ui", "-apple-system", "Segoe UI", "sans-serif"],
    }),
    localFont({
      name: "Geist Mono",
      cssVariable: "--font-mono",
      file: "geist-mono",
      fallbacks: ["ui-monospace", "SF Mono", "Menlo", "monospace"],
    }),
    localFont({
      name: "Source Serif 4",
      cssVariable: "--font-serif",
      file: "source-serif-4-italic",
      weight: "400",
      style: "italic",
      fallbacks: ["Georgia", "Times New Roman", "serif"],
    }),
  ],
});
