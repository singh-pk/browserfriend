// /favicon.ico, for the clients that ask for it whatever a page links: the logo at 32 and 48 px, as
// assets/brand/render.mjs made it.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { ROOT } from "../lib/repo.mjs";

export function GET() {
  return new Response(readFileSync(join(ROOT, "assets/brand/favicon.ico")), {
    headers: { "Content-Type": "image/x-icon" },
  });
}
