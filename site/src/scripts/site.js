// The site's only script, on every page: visit counting, the nav's frosted bar and section marks, things rising into view,
// faster page opens, copy buttons, scrollable tables, the install tabs on the home page, the docs' "On this
// page" highlight, and search. Everything works without it except search.

// Real visits are counted.
setUpAnalytics();

// The nav turns frosted once the page has scrolled.
setUpFrostedNav();

// On the home page, the nav shows which section is being read.
setUpNavSectionMarks();

// Things below the fold rise into place as they come into view.
setUpRevealOnScroll();

// Links to other pages open faster, because the page is fetched as soon as the visitor points at the link.
setUpPrefetch();

// Every code block gets a button that copies its code.
setUpCodeCopyButtons();

// Tables too wide for the page can be scrolled with the keyboard.
setUpScrollableTables();

// "Copy page" copies the page's Markdown.
setUpCopyPageButtons();

// The install tabs switch with a click or with the arrow keys.
setUpTabs();

// "On this page" shows which section of the docs is being read.
setUpOnThisPage();

// Search opens from the nav, from the keyboard, and shows results as the visitor types.
setUpSearch();

// True once the page is scrolled all the way to the bottom (give or take a few pixels).
function isScrolledToBottom() {
  return innerHeight + scrollY >= document.documentElement.scrollHeight - 4;
}

// Cloudflare's beacon loads only on the site's own address, so previews and local builds count nothing, and
// not in a browser that tests and audits drive: one run by automation says so in navigator.webdriver, and
// headless Chrome names itself in its user agent.
function setUpAnalytics() {
  const settings = document.querySelector("meta[name=analytics]");

  const automated = navigator.webdriver || /HeadlessChrome/.test(navigator.userAgent);

  if (!settings || location.hostname !== settings.dataset.host || automated) return;

  const beacon = document.createElement("script");

  beacon.src = "https://static.cloudflareinsights.com/beacon.min.js";
  beacon.dataset.cfBeacon = JSON.stringify({ token: settings.dataset.token });
  document.head.append(beacon);
}

function setUpFrostedNav() {
  const nav = document.querySelector(".nav");

  const updateFrost = () => nav.classList.toggle("stuck", scrollY > 8);

  addEventListener("scroll", updateFrost, { passive: true });
  updateFrost();
}

// The section being read is the last one whose top has passed 35% down the screen, or the last of all once
// the page is scrolled to the bottom. Links to other pages are left alone.
function setUpNavSectionMarks() {
  const navLinks = [...document.querySelectorAll(".nav .links a[href*='#']")];

  const linksWithSections = navLinks
    .map((link) => [link, document.getElementById(link.hash.slice(1))])
    .filter(([, section]) => section);

  if (!linksWithSections.length) return;

  let currentIndex;

  const markCurrentSection = () => {
    const readingLine = innerHeight * 0.35;

    let index;

    if (isScrolledToBottom()) {
      index = linksWithSections.length - 1;
    } else {
      index = linksWithSections.findLastIndex(
        ([, section]) => section.getBoundingClientRect().top <= readingLine,
      );
    }

    if (index === currentIndex) return;

    currentIndex = index;

    linksWithSections.forEach(([link], linkIndex) => {
      if (linkIndex === index) link.setAttribute("aria-current", "true");
      else link.removeAttribute("aria-current");
    });
  };

  addEventListener("scroll", markCurrentSection, { passive: true });
  addEventListener("resize", markCurrentSection, { passive: true });
  markCurrentSection();
}

// [data-reveal] rises itself, or with data-reveal="each" each of its children rises, one after another.
// What is already on screen when the page loads stays put.
function setUpRevealOnScroll() {
  if (!("IntersectionObserver" in window)) return;

  const observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (entry.isIntersecting) {
          entry.target.classList.add("in");
          observer.unobserve(entry.target);
        }
      }
    },
    { rootMargin: "0px 0px -8% 0px", threshold: 0.12 },
  );

  for (const group of document.querySelectorAll("[data-reveal]")) {
    if (group.getBoundingClientRect().top < innerHeight) continue;

    const items = group.dataset.reveal === "each" ? [...group.children] : [group];

    items.forEach((item, i) => {
      item.classList.add("reveal");
      item.style.setProperty("--i", i % 3);
      observer.observe(item);
    });
  }
}

// Browsers without speculation rules (see components/Prerender.astro) fetch a page when the pointer or
// focus reaches a link to it, so it opens from the cache.
function setUpPrefetch() {
  if (HTMLScriptElement.supports?.("speculationrules")) return;

  const fetchedPaths = new Set([location.pathname]);
  const canPrefetch = document.createElement("link").relList.supports?.("prefetch");

  const fetchLinkedPage = (event) => {
    const link = event.target.closest?.("a[href^='/']");

    if (!link || link.pathname.includes(".") || fetchedPaths.has(link.pathname)) return;

    fetchedPaths.add(link.pathname);

    if (canPrefetch) {
      const hint = Object.assign(document.createElement("link"), {
        rel: "prefetch",
        href: link.pathname,
      });

      document.head.append(hint);
    } else {
      fetch(link.pathname, { priority: "low" }).catch(() => {});
    }
  };

  for (const type of ["pointerover", "focusin", "touchstart"]) {
    addEventListener(type, fetchLinkedPage, { passive: true });
  }
}

function setUpCodeCopyButtons() {
  for (const pre of document.querySelectorAll("pre")) {
    const button = Object.assign(document.createElement("button"), {
      type: "button",
      className: "copy",
      textContent: "Copy",
    });

    copyOnClick(button, () => pre.querySelector("code")?.innerText ?? pre.innerText);

    // In the docs the button sits in the code block's bar, so it never covers a long line.
    const codeBar = pre.parentElement.querySelector(":scope > .code-bar");

    (codeBar ?? pre).append(button);
  }

  // A button that copies words given in its data-copy, such as the first request to try on the home page.
  for (const button of document.querySelectorAll("button[data-copy]")) {
    copyOnClick(button, () => button.dataset.copy);
  }
}

// The button copies text(), then says "Copied" for a moment.
function copyOnClick(button, text) {
  button.addEventListener("click", async () => {
    await navigator.clipboard.writeText(text());

    button.textContent = "Copied";
    button.classList.add("done");

    setTimeout(() => {
      button.textContent = "Copy";
      button.classList.remove("done");
    }, 1600);
  });
}

// A table wider than its column scrolls, so it can take keyboard focus to be scrolled. Each one is a
// region named for its section, numbered when a section has more than one, as regions need names of their own.
function setUpScrollableTables() {
  const names = new Set();

  for (const box of document.querySelectorAll(".table")) {
    if (box.scrollWidth > box.clientWidth) {
      const section = headingBefore(box);
      const name = (count) =>
        `Table${count > 1 ? ` ${count}` : ""}${section ? ` in ${section}` : ""}, scrolls sideways`;
      let count = 1;

      while (names.has(name(count))) count++;

      names.add(name(count));
      Object.assign(box, { tabIndex: 0, role: "region", ariaLabel: name(count) });
    }
  }
}

// The text of the nearest heading before an element, or "" if there is none.
function headingBefore(element) {
  for (let at = element; at; at = at.parentElement) {
    for (let before = at.previousElementSibling; before; before = before.previousElementSibling) {
      if (/^H[1-6]$/.test(before.tagName)) return before.textContent.trim();
    }
  }

  return "";
}

// The Markdown comes from the page's .md address.
function setUpCopyPageButtons() {
  for (const button of document.querySelectorAll("[data-copy-md]")) {
    button.addEventListener("click", async () => {
      const response = await fetch(button.dataset.copyMd);
      const markdown = await response.text();

      await navigator.clipboard.writeText(markdown);

      const label = button.querySelector("span") ?? button;
      const originalLabel = label.textContent;

      label.textContent = "Copied";
      button.classList.add("done");

      setTimeout(() => {
        label.textContent = originalLabel;
        button.classList.remove("done");
      }, 1600);
    });
  }
}

// Tabs: [role=tablist] buttons with aria-controls; arrow keys move between them.
// A select with data-tabs="<the tablist's id>" picks the same tabs.
function setUpTabs() {
  for (const list of document.querySelectorAll("[role=tablist]")) {
    const tabs = [...list.querySelectorAll("[role=tab]")];

    // On phones a dropdown stands in for the tabs; each follows the other.
    const dropdown = list.id && document.querySelector(`select[data-tabs="${list.id}"]`);

    const selectTab = (selectedTab) => {
      for (const tab of tabs) {
        const isSelected = tab === selectedTab;

        tab.setAttribute("aria-selected", isSelected);
        tab.tabIndex = isSelected ? 0 : -1;
        document.getElementById(tab.getAttribute("aria-controls")).hidden = !isSelected;
      }

      if (dropdown) dropdown.value = tabs.indexOf(selectedTab);
    };

    dropdown?.addEventListener("change", () => selectTab(tabs[dropdown.value]));

    for (const tab of tabs) {
      tab.addEventListener("click", () => selectTab(tab));

      tab.addEventListener("keydown", (event) => {
        const step = { ArrowRight: 1, ArrowLeft: -1 }[event.key];

        if (!step) return;

        const nextIndex = (tabs.indexOf(tab) + step + tabs.length) % tabs.length;
        const nextTab = tabs[nextIndex];

        selectTab(nextTab);
        nextTab.focus();
      });
    }
  }
}

// It marks the section being read the same way as the home page's nav: the last heading whose top has passed
// 35% down the screen. Short sections at the end never get that far, so at the bottom of the page it marks
// the last one, or the one just picked from the list if that heading is on screen.
function setUpOnThisPage() {
  const toc = document.querySelector(".toc");

  if (!toc) return;

  const linksById = new Map([...toc.querySelectorAll("a")].map((link) => [link.hash.slice(1), link]));
  const headings = [...linksById.keys()].map((id) => document.getElementById(id)).filter(Boolean);

  let pickedHeading = null;

  const markCurrentHeading = () => {
    const readingLine = innerHeight * 0.35;

    let current =
      headings.findLast((heading) => heading.getBoundingClientRect().top <= readingLine) ?? headings[0];

    if (isScrolledToBottom()) {
      const pickedIsOnScreen = pickedHeading && pickedHeading.getBoundingClientRect().top < innerHeight;

      current = pickedIsOnScreen ? pickedHeading : headings.at(-1);
    }

    for (const [id, link] of linksById) {
      link.toggleAttribute("aria-current", id === current?.id);
    }
  };

  toc.addEventListener("click", (event) => {
    const link = event.target.closest("a");

    if (link) {
      pickedHeading = document.getElementById(link.hash.slice(1));
      requestAnimationFrame(markCurrentHeading);
    }
  });

  // The pick lasts until the reader scrolls on their own (the jump to it scrolls smoothly, past other headings).
  const forgetPick = () => {
    pickedHeading = null;
  };

  for (const type of ["wheel", "touchstart", "keydown"]) {
    addEventListener(type, forgetPick, { passive: true });
  }

  addEventListener("scroll", markCurrentHeading, { passive: true });
  addEventListener("resize", markCurrentHeading, { passive: true });
  markCurrentHeading();
}

// Pagefind's index is loaded the first time the dialog opens.
function setUpSearch() {
  const dialog = document.getElementById("search");
  const input = dialog.querySelector("input");
  const resultList = dialog.querySelector("ol");

  let pagefind;
  let latestSearch = 0;

  const openSearch = async () => {
    if (!dialog.open) dialog.showModal();

    input.select();

    try {
      // A variable, not a literal: the dev server would try to resolve the file, which only a build makes.
      const indexURL = "/pagefind/pagefind.js";

      pagefind ??= await import(/* @vite-ignore */ indexURL);
    } catch {
      resultList.innerHTML =
        '<li class="empty">Search works on the built site (bun run build, then bun run preview).</li>';
    }
  };

  input.addEventListener("input", async () => {
    if (!pagefind) return;

    const query = input.value.trim();
    const thisSearch = ++latestSearch;

    if (!query) {
      resultList.innerHTML = "";

      return;
    }

    const found = await pagefind.debouncedSearch(query, {}, 120);

    // A newer search has started while this one waited, so its results are dropped.
    if (!found || thisSearch !== latestSearch) return;

    const pages = await Promise.all(found.results.slice(0, 8).map((result) => result.data()));

    if (thisSearch !== latestSearch) return;

    if (pages.length) {
      resultList.innerHTML = pages.map(renderPage).join("");
    } else {
      resultList.innerHTML = `<li class="empty">Nothing found for “${escapeHtml(query)}”.</li>`;
    }
  });

  // Up and down arrows move through the results; Enter follows the first.
  dialog.addEventListener("keydown", (event) => {
    const resultLinks = [...resultList.querySelectorAll("a")];

    if (!resultLinks.length) return;

    const focusedIndex = resultLinks.indexOf(document.activeElement);

    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();

      let nextIndex;

      if (event.key === "ArrowDown") nextIndex = Math.min(focusedIndex + 1, resultLinks.length - 1);
      else nextIndex = focusedIndex - 1;

      // Going up past the first result returns to the search box.
      const nextFocus = nextIndex < 0 ? input : resultLinks[nextIndex];

      nextFocus.focus();
    } else if (event.key === "Enter" && document.activeElement === input) {
      event.preventDefault();
      location.href = resultLinks[0].href;
    }
  });

  // A click on the backdrop, outside the dialog's box, closes it.
  dialog.addEventListener("click", (event) => {
    if (event.target === dialog) dialog.close();
  });

  for (const button of document.querySelectorAll("[data-search]")) {
    button.addEventListener("click", openSearch);
  }

  // Cmd+K or Ctrl+K opens search anywhere; "/" opens it unless the visitor is typing in a field.
  addEventListener("keydown", (event) => {
    const focused = document.activeElement;
    const isTyping = /^(INPUT|TEXTAREA|SELECT)$/.test(focused?.tagName) || focused?.isContentEditable;

    const pressedShortcut = (event.metaKey || event.ctrlKey) && event.key === "k";
    const pressedSlash = event.key === "/" && !isTyping;

    if (pressedShortcut || pressedSlash) {
      event.preventDefault();
      openSearch();
    }
  });
}

// Each page found shows up to two of its matching sections, or itself if Pagefind found no sections.
function renderPage(page) {
  const sections = page.sub_results?.length ? page.sub_results.slice(0, 2) : [page];

  return sections.map((section) => renderResult(page, section)).join("");
}

// One search result: the page's title, the section's title if it differs, and Pagefind's excerpt (which is
// already HTML, with the matched words marked). Links drop the ".html" that Pagefind adds.
function renderResult(page, section) {
  const pageTitle = page.meta.title;
  const url = section.url.replace(/\.html(?=#|$)/, "");

  let title = escapeHtml(pageTitle);

  if (section.title && section.title !== pageTitle) title += ` · ${escapeHtml(section.title)}`;

  return `<li><a href="${escapeHtml(url)}"><b>${title}</b><span>${section.excerpt}</span></a></li>`;
}

// Makes text safe to put inside HTML.
function escapeHtml(text) {
  const entities = { "&": "amp", "<": "lt", ">": "gt", '"': "quot" };

  return text.replace(/[&<>"]/g, (character) => `&${entities[character]};`);
}
