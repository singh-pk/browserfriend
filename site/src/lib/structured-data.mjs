// The structured data (JSON-LD) search and answer engines read: one graph per page with the site, the
// page and its maker, plus what each page adds: the app on the home page, an article and breadcrumbs in
// the docs, and the questions and answers on the FAQ.
import { NPM, REPO, SITE, X_CREATOR, X_SITE, xProfile } from "./config.mjs";
import { plainText } from "./markdown.mjs";
import { cardFile, meta } from "./seo.mjs";

const WEBSITE_ID = `${SITE}/#website`;
const MAKER_ID = `${SITE}/#maker`;

// The project's own profiles elsewhere.
export const PROFILES = [REPO, NPM, ...(X_SITE ? [xProfile(X_SITE)] : [])];

// One graph for a page: the site, the page, its maker, and the page's own items.
export function pageGraph({ path, title, description }, items = []) {
  const url = SITE + path;

  return {
    "@context": "https://schema.org",
    "@graph": [
      {
        "@type": "WebSite",
        "@id": WEBSITE_ID,
        url: `${SITE}/`,
        name: "browserfriend",
        inLanguage: "en-US",
        publisher: { "@id": MAKER_ID },
      },
      {
        "@type": "WebPage",
        "@id": url,
        url,
        name: title,
        description,
        inLanguage: "en-US",
        isPartOf: { "@id": WEBSITE_ID },
        primaryImageOfPage: { "@type": "ImageObject", url: SITE + cardFile(path), width: 1200, height: 630 },
      },
      {
        "@type": "Person",
        "@id": MAKER_ID,
        name: `@${X_CREATOR}`,
        url: xProfile(X_CREATOR),
        sameAs: [xProfile(X_CREATOR), "https://github.com/singh-pk"],
      },
      ...items,
    ],
  };
}

// The home page's item: browserfriend itself.
export function softwareApplication({ description, version, requirements, features }) {
  return {
    "@type": "SoftwareApplication",
    name: "browserfriend",
    url: `${SITE}/`,
    description,
    applicationCategory: "DeveloperApplication",
    operatingSystem: "macOS, Linux, Windows",
    softwareVersion: version.replace(/^v/, ""),
    softwareRequirements: requirements,
    license: "https://www.apache.org/licenses/LICENSE-2.0",
    codeRepository: REPO,
    isAccessibleForFree: true,
    offers: { "@type": "Offer", price: "0", priceCurrency: "USD" },
    featureList: features,
    image: SITE + cardFile("/"),
    sameAs: PROFILES,
    author: { "@id": MAKER_ID },
    publisher: { "@id": MAKER_ID },
  };
}

// A docs page's items: the article, its breadcrumbs, and on a page of questions, the questions with their
// answers (from the rendered HTML).
export function docsItems(page, html) {
  const url = SITE + page.url;
  const crumbs = [
    { name: "browserfriend", item: `${SITE}/` },
    { name: "Docs", item: `${SITE}/docs` },
    ...(page.url === "/docs" ? [] : [{ name: page.name, item: url }]),
  ];

  const items = [
    {
      "@type": "TechArticle",
      headline: page.name,
      description: meta(page.url).description,
      url,
      inLanguage: "en-US",
      image: SITE + cardFile(page.url),
      isPartOf: { "@id": WEBSITE_ID },
      mainEntityOfPage: { "@id": url },
      author: { "@id": MAKER_ID },
      publisher: { "@id": MAKER_ID },
      about: { "@type": "SoftwareApplication", name: "browserfriend", url: `${SITE}/` },
    },
    {
      "@type": "BreadcrumbList",
      itemListElement: crumbs.map((crumb, i) => ({ "@type": "ListItem", position: i + 1, ...crumb })),
    },
  ];

  if (page.path === "docs/faq.md") items.push(faqPage(html));

  return items;
}

function faqPage(html) {
  const questions = html.matchAll(/<h3 id="[^"]+">([\s\S]*?)<\/h3>([\s\S]*?)(?=<h[23] |<hr|$)/g);

  return {
    "@type": "FAQPage",
    mainEntity: [...questions].map(([, question, answer]) => ({
      "@type": "Question",
      name: plainText(question),
      acceptedAnswer: { "@type": "Answer", text: plainText(answer) },
    })),
  };
}
