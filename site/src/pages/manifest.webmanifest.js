// The web manifest: the name, colours and icons a browser uses when the site is installed or pinned.
import icon192 from "../../../assets/brand/icon-192.png?url";
import icon512 from "../../../assets/brand/icon-512.png?url";
import maskable from "../../../assets/brand/icon-maskable-512.png?url";
import { color } from "../lib/tokens.mjs";

export function GET() {
  return new Response(
    JSON.stringify(
      {
        name: "browserfriend",
        short_name: "browserfriend",
        description: "An open-source browser MCP server that lets AI agents use a real Chrome like a person.",
        start_url: "/",
        display: "browser",
        background_color: color("bg"),
        theme_color: color("bg"),
        icons: [
          { src: icon192, sizes: "192x192", type: "image/png" },
          { src: icon512, sizes: "512x512", type: "image/png" },
          { src: maskable, sizes: "512x512", type: "image/png", purpose: "maskable" },
        ],
      },
      null,
      2,
    ) + "\n",
    { headers: { "Content-Type": "application/manifest+json" } },
  );
}
