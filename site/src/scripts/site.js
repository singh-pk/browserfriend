// The site's only script, on every page: the nav's frosted bar, copy buttons on code, search, the install
// tabs on the home page, and the docs' "On this page" highlight. Everything works without it except search.

// The nav turns frosted once the page has scrolled.
const nav = document.querySelector(".nav");
const stick = () => nav.classList.toggle("stuck", scrollY > 8);
addEventListener("scroll", stick, { passive: true });
stick();

// On the home page the nav marks the section being read: the last one whose top has passed 35% down the
// screen, or the last of all once the page is scrolled to the bottom. Links to other pages are left alone.
const spots = [...nav.querySelectorAll(".links a[href*='#']")]
  .map((a) => [a, document.getElementById(a.hash.slice(1))])
  .filter(([, s]) => s);
if (spots.length) {
  let cur;
  const mark = () => {
    const line = innerHeight * 0.35,
      end = innerHeight + scrollY >= document.documentElement.scrollHeight - 4;
    const i = end ? spots.length - 1 : spots.findLastIndex(([, s]) => s.getBoundingClientRect().top <= line);
    if (i === cur) return;
    cur = i;
    spots.forEach(([a], k) =>
      k === i ? a.setAttribute("aria-current", "true") : a.removeAttribute("aria-current"),
    );
  };
  addEventListener("scroll", mark, { passive: true });
  addEventListener("resize", mark, { passive: true });
  mark();
}

// Things below the fold rise into place as they come into view: [data-reveal] itself, or with
// data-reveal="each" each of its children, one after another. What is already on screen stays put.
const io =
  "IntersectionObserver" in window &&
  new IntersectionObserver(
    (entries) => {
      for (const e of entries)
        if (e.isIntersecting) {
          e.target.classList.add("in");
          io.unobserve(e.target);
        }
    },
    { rootMargin: "0px 0px -8% 0px", threshold: 0.12 },
  );
for (const group of document.querySelectorAll("[data-reveal]")) {
  if (!io || group.getBoundingClientRect().top < innerHeight) continue;
  const items = group.dataset.reveal === "each" ? [...group.children] : [group];
  items.forEach((el, i) => {
    el.classList.add("reveal");
    el.style.setProperty("--i", i % 3);
    io.observe(el);
  });
}

// Browsers without speculation rules (see components/Prerender.astro) fetch a page when the pointer or
// focus reaches a link to it, so it opens from the cache.
if (!HTMLScriptElement.supports?.("speculationrules")) {
  const done = new Set([location.pathname]);
  const link = document.createElement("link").relList.supports?.("prefetch");
  const warm = (e) => {
    const a = e.target.closest?.("a[href^='/']");
    if (!a || a.pathname.includes(".") || done.has(a.pathname)) return;
    done.add(a.pathname);
    if (link)
      document.head.append(
        Object.assign(document.createElement("link"), { rel: "prefetch", href: a.pathname }),
      );
    else fetch(a.pathname, { priority: "low" }).catch(() => {});
  };
  for (const type of ["pointerover", "focusin", "touchstart"])
    addEventListener(type, warm, { passive: true });
}

// A copy button on every code block.
for (const pre of document.querySelectorAll("pre")) {
  const button = Object.assign(document.createElement("button"), {
    type: "button",
    className: "copy",
    textContent: "Copy",
  });
  button.addEventListener("click", async () => {
    await navigator.clipboard.writeText(pre.querySelector("code")?.innerText ?? pre.innerText);
    button.textContent = "Copied";
    button.classList.add("done");
    setTimeout(() => {
      button.textContent = "Copy";
      button.classList.remove("done");
    }, 1600);
  });
  // In the docs the button sits in the code block's bar, so it never covers a long line.
  (pre.parentElement.querySelector(":scope > .code-bar") ?? pre).append(button);
}

// A table wider than its column scrolls, so it can take keyboard focus to be scrolled.
for (const box of document.querySelectorAll(".table")) {
  if (box.scrollWidth > box.clientWidth)
    Object.assign(box, { tabIndex: 0, role: "region", ariaLabel: "Table, scrolls sideways" });
}

// "Copy page": the page's Markdown, from its .md address.
for (const button of document.querySelectorAll("[data-copy-md]")) {
  button.addEventListener("click", async () => {
    const text = await (await fetch(button.dataset.copyMd)).text();
    await navigator.clipboard.writeText(text);
    const label = button.querySelector("span") ?? button,
      text0 = label.textContent;
    label.textContent = "Copied";
    button.classList.add("done");
    setTimeout(() => {
      label.textContent = text0;
      button.classList.remove("done");
    }, 1600);
  });
}

// Tabs: [role=tablist] buttons with aria-controls; arrow keys move between them.
for (const list of document.querySelectorAll("[role=tablist]")) {
  const tabs = [...list.querySelectorAll("[role=tab]")];
  const pick = (tab) => {
    for (const t of tabs) {
      const on = t === tab;
      t.setAttribute("aria-selected", on);
      t.tabIndex = on ? 0 : -1;
      document.getElementById(t.getAttribute("aria-controls")).hidden = !on;
    }
  };
  for (const tab of tabs) {
    tab.addEventListener("click", () => pick(tab));
    tab.addEventListener("keydown", (e) => {
      const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
      if (!step) return;
      const next = tabs[(tabs.indexOf(tab) + step + tabs.length) % tabs.length];
      pick(next);
      next.focus();
    });
  }
}

// "On this page": marks the section being read, the same way as the home page's nav: the last heading whose
// top has passed 35% down the screen. Short sections at the end never get that far, so at the bottom of the
// page it marks the last one, or the one just picked from the list if that heading is on screen.
const toc = document.querySelector(".toc");
if (toc) {
  const links = new Map([...toc.querySelectorAll("a")].map((a) => [a.hash.slice(1), a]));
  const heads = [...links.keys()].map((id) => document.getElementById(id)).filter(Boolean);
  let picked = null;
  const mark = () => {
    const end = innerHeight + scrollY >= document.documentElement.scrollHeight - 4;
    let current = heads.findLast((h) => h.getBoundingClientRect().top <= innerHeight * 0.35) ?? heads[0];
    if (end) current = picked && picked.getBoundingClientRect().top < innerHeight ? picked : heads.at(-1);
    for (const [id, a] of links) a.toggleAttribute("aria-current", id === current?.id);
  };
  toc.addEventListener("click", (e) => {
    const a = e.target.closest("a");
    if (a) {
      picked = document.getElementById(a.hash.slice(1));
      requestAnimationFrame(mark);
    }
  });
  // The pick lasts until the reader scrolls on their own (the jump to it scrolls smoothly, past other headings).
  for (const type of ["wheel", "touchstart", "keydown"])
    addEventListener(
      type,
      () => {
        picked = null;
      },
      { passive: true },
    );
  addEventListener("scroll", mark, { passive: true });
  addEventListener("resize", mark, { passive: true });
  mark();
}

// Search: Pagefind's index, loaded the first time the dialog opens.
const dialog = document.getElementById("search");
const input = dialog.querySelector("input");
const results = dialog.querySelector("ol");
let pagefind;

async function open() {
  if (!dialog.open) dialog.showModal();
  input.select();
  try {
    pagefind ??= await import(/* @vite-ignore */ "/pagefind/pagefind.js");
  } catch {
    results.innerHTML =
      '<li class="empty">Search works on the built site (npm run build, then npm run preview).</li>';
  }
}

const escape = (s) =>
  s.replace(/[&<>"]/g, (c) => `&${{ "&": "amp", "<": "lt", ">": "gt", '"': "quot" }[c]};`);
let latest = 0;
input.addEventListener("input", async () => {
  if (!pagefind) return;
  const query = input.value.trim(),
    ask = ++latest;
  if (!query) {
    results.innerHTML = "";
    return;
  }
  const found = await pagefind.debouncedSearch(query, {}, 120);
  if (!found || ask !== latest) return;
  const hits = await Promise.all(found.results.slice(0, 8).map((r) => r.data()));
  if (ask !== latest) return;
  results.innerHTML = hits.length
    ? hits
        .flatMap((page) =>
          (page.sub_results?.length ? page.sub_results.slice(0, 2) : [page]).map(
            (sub) =>
              `<li><a href="${escape(sub.url.replace(/\.html(?=#|$)/, ""))}"><b>${escape(page.meta.title)}${sub.title && sub.title !== page.meta.title ? ` · ${escape(sub.title)}` : ""}</b><span>${sub.excerpt}</span></a></li>`,
          ),
        )
        .join("")
    : `<li class="empty">Nothing found for “${escape(query)}”.</li>`;
});

// Up and down arrows move through the results; Enter follows the first.
dialog.addEventListener("keydown", (e) => {
  const items = [...results.querySelectorAll("a")];
  if (!items.length) return;
  const at = items.indexOf(document.activeElement);
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    const next = e.key === "ArrowDown" ? Math.min(at + 1, items.length - 1) : at - 1;
    (next < 0 ? input : items[next]).focus();
  } else if (e.key === "Enter" && document.activeElement === input) {
    e.preventDefault();
    location.href = items[0].href;
  }
});
dialog.addEventListener("click", (e) => {
  if (e.target === dialog) dialog.close();
});
for (const b of document.querySelectorAll("[data-search]")) b.addEventListener("click", open);
addEventListener("keydown", (e) => {
  const typing =
    /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName) ||
    document.activeElement?.isContentEditable;
  if (((e.metaKey || e.ctrlKey) && e.key === "k") || (e.key === "/" && !typing)) {
    e.preventDefault();
    open();
  }
});
