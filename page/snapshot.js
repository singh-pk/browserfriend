// The page snapshot, run in the isolated world: the page's visible text in reading order, as lines of
// strings and controls ({ref, role, name, value, state, href}). Hidden content (display, visibility,
// opacity, zero-size clipped boxes such as sr-only text) never appears. Refs stay the same for an
// element as long as the document lives (PG.ref). scope is 'view' (only what is in the viewport) or
// 'full'.
(scope => {
  const viewOnly = scope === 'view';
  const viewWidth = innerWidth;
  const viewHeight = innerHeight;

  const MAX_NAME = 100;
  const MAX_VALUE = 100;
  const MAX_HREF = 120;

  // Roles that make any element a control.
  const CONTROL_ROLES = new Set([
    'button', 'link', 'checkbox', 'radio', 'tab', 'menuitem', 'menuitemcheckbox', 'menuitemradio',
    'option', 'switch', 'textbox', 'searchbox', 'combobox', 'slider', 'spinbutton', 'treeitem',
  ]);

  // The role of an <input> by its type; any other type is a textbox.
  const INPUT_ROLES = {
    checkbox: 'checkbox', radio: 'radio', submit: 'button', button: 'button', reset: 'button',
    image: 'button', range: 'slider', file: 'file', search: 'searchbox',
  };

  // Controls that hold a value, shown after their name.
  const VALUE_ROLES = new Set(['textbox', 'searchbox', 'combobox', 'slider', 'spinbutton']);

  // Buttons whose value is their caption, and the caption an input shows when it has no value.
  const CAPTIONED_INPUTS = new Set(['submit', 'button', 'reset']);
  const DEFAULT_CAPTIONS = { submit: 'Submit', reset: 'Reset' };

  // Controls a label can wrap.
  const LABELLED_TAGS = new Set(['SELECT', 'INPUT', 'TEXTAREA', 'BUTTON']);

  // Elements whose text is not on the page: code, frames (another document), svg, and select options
  // (the select shows its value).
  const SKIPPED_TAGS = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'HEAD', 'IFRAME', 'svg', 'OPTION']);

  const HEADING = /^H([1-6])$/;

  // Frames that hold a captcha; "captcha" covers reCAPTCHA and hCaptcha.
  const CAPTCHA_FRAMES = 'iframe[src*="captcha"], iframe[src*="challenges.cloudflare"], iframe[src*="arkoselabs"]';

  // Cloudflare's "checking your browser" page.
  const CHALLENGE_TITLE = /^Just a moment/;

  const clean = text => (text || '').replace(/\s+/g, ' ').trim();

  const inView = box => box.bottom > 0 && box.top < viewHeight && box.right > 0 && box.left < viewWidth;

  function roleOf(el) {
    const role = el.getAttribute('role');
    if (role && CONTROL_ROLES.has(role)) return role;

    switch (el.tagName) {
      case 'A': return el.hasAttribute('href') ? 'link' : null;
      case 'BUTTON': case 'SUMMARY': return 'button';
      case 'SELECT': return 'combobox';
      case 'TEXTAREA': return 'textbox';
      case 'INPUT': return el.type === 'hidden' ? null : INPUT_ROLES[el.type] || 'textbox';
    }

    // Only the outermost editable element: what is inside it is its value.
    if (el.isContentEditable && !el.parentElement?.isContentEditable) return 'textbox';

    // Anything else that takes a click or the keyboard focus.
    return el.hasAttribute('onclick') || el.getAttribute('tabindex') === '0' ? 'clickable' : null;
  }

  // The text of the elements an aria-labelledby lists.
  function textOfIds(ids) {
    const texts = (ids || '').split(/\s+/).map(id => id && document.getElementById(id)?.innerText);
    return clean(texts.join(' '));
  }

  // A label's own words. A label can wrap its control, at any depth, and the control's text is not the
  // label's: a wrapped select would add all its options to the name.
  function labelText(node) {
    if (!node) return '';
    if (node.nodeType === Node.TEXT_NODE) return node.data;
    if (LABELLED_TAGS.has(node.tagName)) return ' ';
    return [...node.childNodes].map(labelText).join('');
  }

  // The first of these that is not empty, in the order browsers name controls. A control that holds a value shows the value as its content
  // (a select its options, an editable box its text), so its content is not its name.
  function accessibleName(el, role) {
    const namedByContent = !VALUE_ROLES.has(role);
    const name = clean(el.getAttribute('aria-label'))
      || textOfIds(el.getAttribute('aria-labelledby'))
      || clean(labelText(el.labels?.[0]))
      || caption(el)
      || namedByContent && (
        clean(el.innerText)
        || clean(el.querySelector('img[alt]')?.alt)
        || clean(el.querySelector('[title]')?.title))
      || clean(el.placeholder)
      || clean(el.title);
    return name.slice(0, MAX_NAME);
  }

  // The words a button input shows: its value, else the browser's own caption; an image shows its alt.
  function caption(el) {
    if (el.tagName === 'INPUT' && el.type === 'image') return clean(el.alt);
    if (!CAPTIONED_INPUTS.has(el.type)) return '';
    return clean(el.value) || (el.tagName === 'INPUT' && DEFAULT_CAPTIONS[el.type]) || '';
  }

  function valueOf(el) {
    if (el.tagName === 'SELECT') return el.selectedOptions[0]?.text;
    if (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA') {
      // Whether a password is filled in, never the password.
      return el.type === 'password' && el.value ? '***' : el.value;
    }
    // An editable element or an ARIA widget: the value it states, else its text.
    return el.getAttribute('aria-valuetext') || el.getAttribute('aria-valuenow') || el.innerText;
  }

  function stateOf(el) {
    const checked = el.getAttribute('aria-checked');
    const pressed = el.getAttribute('aria-pressed');
    const expanded = el.getAttribute('aria-expanded');
    const states = [];
    if (el.checked || checked === 'true' || el.getAttribute('aria-selected') === 'true') states.push('checked');
    if (el.indeterminate || checked === 'mixed' || pressed === 'mixed') states.push('mixed');
    if (pressed === 'true') states.push('pressed');
    if (el.disabled || el.getAttribute('aria-disabled') === 'true') states.push('disabled');
    if (expanded) states.push(expanded === 'true' ? 'expanded' : 'collapsed');
    return states.join(' ');
  }

  // A link's target: the path on this site, else the whole URL.
  function shortHref(url) {
    try {
      const target = new URL(url);
      const shown = target.origin === location.origin ? target.pathname + target.search : target.href;
      return shown.slice(0, MAX_HREF);
    } catch {
      return '';
    }
  }

  function control(el, role) {
    const c = { ref: PG.ref(el), role, name: accessibleName(el, role) };

    if (VALUE_ROLES.has(role)) {
      const value = clean(valueOf(el));
      if (value) c.value = value.slice(0, MAX_VALUE);
    }

    const state = stateOf(el);
    if (state) c.state = state;

    if (role === 'link') c.href = shortHref(el.href);
    return c;
  }

  // The snapshot is built a line at a time: current holds the parts (strings and controls) of the line
  // being read, and endLine moves it to lines.
  const lines = [];
  let current = [];

  // A heading's '#' mark waits for the heading's first words, so a heading with nothing to show (out
  // of view, or empty) leaves no stray mark.
  let headingMark = '';

  function add(part) {
    if (headingMark && (typeof part !== 'string' || part.trim())) {
      const mark = headingMark;
      headingMark = '';
      add(mark);
    }

    const last = current.length - 1;
    if (typeof part === 'string' && typeof current[last] === 'string') current[last] += part;
    else current.push(part);
  }

  function endLine() {
    const parts = current.map(part => typeof part === 'string' ? part.replace(/\s+/g, ' ') : part);
    current = [];

    // A line neither starts nor ends with spaces or a table cell's separator.
    if (typeof parts[0] === 'string') parts[0] = parts[0].replace(/^[\s|]+/, '');
    const last = parts.length - 1;
    if (typeof parts[last] === 'string') parts[last] = parts[last].replace(/[\s|]+$/, '');

    const kept = parts.filter(part => part !== '');
    if (kept.length) lines.push(kept);
  }

  function walkText(node) {
    if (viewOnly) {
      const range = document.createRange();
      range.selectNodeContents(node);
      if (!inView(range.getBoundingClientRect())) return;
    }
    add(node.data);
  }

  // shown is whether the parent's visibility lets its own text show. Visibility is not like display or
  // opacity: a child of a visibility:hidden element can set it back to visible, so it is checked per
  // node rather than ending the walk.
  function walk(node, shown) {
    if (node.nodeType === Node.TEXT_NODE) {
      if (shown) walkText(node);
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE || SKIPPED_TAGS.has(node.tagName)) return;

    const el = node;
    const style = getComputedStyle(el);
    const visible = style.visibility === 'visible';
    const box = el.getBoundingClientRect();

    // display:contents draws no box of its own, only its children's, so only they can be checked.
    if (style.display !== 'contents') {
      if (!el.checkVisibility({ opacityProperty: true })) return;

      // Screen-reader-only text is drawn in a box of a pixel or less with the overflow clipped: a
      // person never sees it, so the model does not read it.
      if (box.width <= 1 && box.height <= 1 && style.overflow !== 'visible') return;
    }

    // A block starts and ends a line; inline boxes and table cells continue the line they are on.
    const display = style.display;
    const isBlock = !display.startsWith('inline') && display !== 'contents' && display !== 'table-cell';
    if (isBlock || el.tagName === 'BR') endLine();
    if (display === 'table-cell') add(' | ');

    const heading = HEADING.exec(el.tagName);
    if (heading) headingMark = '#'.repeat(Number(heading[1])) + ' ';

    // A control is one part, named from its text; anything else is read for its children.
    const role = visible && roleOf(el);
    if (role) {
      if (!viewOnly || inView(box)) add(control(el, role));
    } else {
      for (const child of el.shadowRoot?.childNodes || []) walk(child, visible);
      for (const child of el.childNodes) walk(child, visible);
    }

    if (heading) headingMark = '';
    if (isBlock) endLine();
  }

  walk(document.body, true);
  endLine();

  return {
    url: location.href,
    title: document.title,
    lines,
    captcha: !!document.querySelector(CAPTCHA_FRAMES) || CHALLENGE_TITLE.test(document.title),
    more: viewOnly && scrollY + viewHeight < document.documentElement.scrollHeight - 4,
  };
})
