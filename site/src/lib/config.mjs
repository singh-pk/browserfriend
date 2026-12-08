// The project's addresses and accounts: where the site and the code live, and its profiles elsewhere.

export const SITE = "https://browserfriend.pages.dev";
export const REPO = "https://github.com/singh-pk/browserfriend";
export const NPM = "https://www.npmjs.com/package/browserfriend";

// browserfriend's own X account; null until it exists, and pages then carry no twitter:site.
export const X_SITE = null;

// The maker's X account, credited in the footer and the structured data.
export const X_CREATOR = "heypksn";

export const xProfile = (handle) => `https://x.com/${handle}`;

// Cloudflare Web Analytics' site token, for browserfriend.pages.dev. Public: it is sent with every page view.
// Set it to "" and the site loads no analytics.
export const ANALYTICS_TOKEN = "16ad8042e90440ca9a3c5458c758c622";
