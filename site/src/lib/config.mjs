// The project's addresses and accounts: where the site and the code live, and its profiles elsewhere.
// The addresses are the npm package's (package.json), the one place they are written.
import { read } from "./repo.mjs";

const npmPackage = JSON.parse(read("package.json"));

export const SITE = npmPackage.homepage;
export const REPO = npmPackage.repository.url.replace(/^git\+/, "").replace(/\.git$/, "");
export const NPM = `https://www.npmjs.com/package/${npmPackage.name}`;

// The maker's GitHub profile: the repository's owner.
export const GITHUB_OWNER = REPO.replace(/\/[^/]+$/, "");

// browserfriend's own X account; null until it exists, and pages then carry no twitter:site.
export const X_SITE = null;

// The maker's X account, credited in the footer and the structured data.
export const X_CREATOR = "heypksn";

export const xProfile = (handle) => `https://x.com/${handle}`;

// Cloudflare Web Analytics' site token, for browserfriend.pages.dev. Public: it is sent with every page view.
// Set it to "" and the site loads no analytics.
export const ANALYTICS_TOKEN = "16ad8042e90440ca9a3c5458c758c622";
