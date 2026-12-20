// The page snapshot, run in the isolated world: the page's visible text in reading order, as lines of
// strings and controls ({ref, role, name, value, state, href}). Hidden content (display, visibility,
// opacity, zero-size clipped boxes such as sr-only text) never appears, except a checkbox, radio or file
// input a form hides behind its label: it shows where the label does (pageTools.labelFor). Refs stay the same for an
// element as long as the document lives (pageTools.ref). Only what is in the viewport unless full. A
// frame from the same origin is read in place; a frame from another origin, which this script cannot
// read, is a part {frame: ref, src} that Go reads in the frame's own world and puts in its place. Run in
// such a frame, the script reads the part of the page the frame shows (pageTools.place).
((full, checkboxes) => {
  const place = pageTools.place();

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

  // Button inputs whose value is their caption, and the caption one shows when it has no value.
  const CAPTIONED_INPUTS = new Set(['submit', 'button', 'reset']);
  const DEFAULT_CAPTIONS = { submit: 'Submit', reset: 'Reset' };

  // Controls a label can wrap.
  const LABELLED_TAGS = new Set(['SELECT', 'INPUT', 'TEXTAREA', 'BUTTON']);

  // Elements whose text is not on the page: code, svg, and select options (the select shows its value).
  const SKIPPED_TAGS = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'HEAD', 'svg', 'OPTION']);

  // A frame from another site is listed only when it is this big on each side: smaller ones are tracking
  // pixels and tiny badges, while an embedded button is still listed.
  const MIN_FRAME = 20;

  const HEADING = /^H([1-6])$/;

  // Frames that serve ads: listed with their address, not read.
  const AD_FRAMES = /doubleclick\.net|googlesyndication\.com|adservice\.|amazon-adsystem\.com|adnxs\.com|taboola\.com|outbrain\.com|criteo\.|moatads\.com/;

  // Frames that hold a captcha; "captcha" covers reCAPTCHA and hCaptcha.
  const CAPTCHA_FRAMES = 'iframe[src*="captcha"], iframe[src*="challenges.cloudflare"], iframe[src*="arkoselabs"]';

  // The captcha frames that only ask for a click on a checkbox: Turnstile, reCAPTCHA's anchor and
  // hCaptcha's checkbox. Read when checkboxes is on; a puzzle's frame never is.
  const CHECKBOX_FRAMES = 'iframe[src*="challenges.cloudflare"], iframe[src*="recaptcha"][src*="/anchor"], iframe[src*="hcaptcha"][src*="frame=checkbox"]';

  // Cloudflare's "checking your browser" page.
  const CHALLENGE_TITLE = /^Just a moment/;

  const clean = text => (text || '').replace(/\s+/g, ' ').trim();

  // Where the document being read sits: boxes in a frame are measured from the frame's corner, so shift
  // moves them to the page's, and clip is the part of the page the frame shows.
  let shift = { x: place.x, y: place.y };
  let clip = place.clip;

  const inView = box => box.bottom + shift.y > clip.top && box.top + shift.y < clip.bottom && box.right + shift.x > clip.left && box.left + shift.x < clip.right;

  function roleOf(element) {
    const role = element.getAttribute('role');
    if (role && CONTROL_ROLES.has(role)) return role;

    switch (element.tagName) {
      case 'A': return element.hasAttribute('href') ? 'link' : null;
      case 'BUTTON': case 'SUMMARY': return 'button';
      case 'SELECT': return 'combobox';
      case 'TEXTAREA': return 'textbox';
      case 'INPUT': return element.type === 'hidden' ? null : INPUT_ROLES[element.type] || 'textbox';
    }

    // Only the outermost editable element: what is inside it is its value.
    if (element.isContentEditable && !element.parentElement?.isContentEditable) return 'textbox';

    // Anything else that takes a click or the keyboard focus, unless it holds controls of its own: a
    // focusable column or card is read for what is in it.
    if (!element.hasAttribute('onclick') && element.getAttribute('tabindex') !== '0') return null;
    return pageTools.root(element) || holdsControls(element) ? null : 'clickable';
  }

  const INNER_CONTROLS = ['a[href]', 'button', 'input:not([type=hidden])', 'select', 'textarea', 'summary', '[onclick]',
    '[tabindex="0"]', '[contenteditable=""]', '[contenteditable="true"]', ...[...CONTROL_ROLES].map(role => `[role="${role}"]`)].join(',');

  // Whether root holds a control, in its own tree or a shadow root anywhere in it.
  function holdsControls(root) {
    return !!root.querySelector(INNER_CONTROLS) || [...root.querySelectorAll('*')].some(element => pageTools.root(element) && holdsControls(pageTools.root(element)));
  }

  // Whether element is a checkbox or radio made see-through so its label can draw it (a custom
  // checkbox): the label shows, and a click on the box still reaches the input.
  function drawnByLabel(element) {
    return element.tagName === 'INPUT' && (element.type === 'checkbox' || element.type === 'radio') && element.checkVisibility()
      && !!element.labels?.[0]?.checkVisibility({ opacityProperty: true });
  }

  // The text of the elements an aria-labelledby lists.
  function textOfIds(element, ids) {
    const texts = (ids || '').split(/\s+/).map(id => id && element.getRootNode().getElementById?.(id)?.innerText);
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
  function accessibleName(element, role) {
    const namedByContent = !VALUE_ROLES.has(role);
    const name = clean(element.getAttribute('aria-label'))
      || textOfIds(element, element.getAttribute('aria-labelledby'))
      || clean(labelText(element.labels?.[0]))
      || caption(element)
      || namedByContent && (
        clean(element.innerText)
        || clean(element.querySelector('img[alt]')?.alt)
        || clean(element.querySelector('[title]')?.title))
      || clean(element.placeholder)
      || clean(element.title)
      || (element.tagName === 'BUTTON' ? clean(element.value) : ''); // an empty button's one clue

    return name.slice(0, MAX_NAME);
  }

  // The words a button input shows: its value, else the browser's own caption; an image shows its alt.
  // A <button> shows its content, not its value.
  function caption(element) {
    if (element.tagName !== 'INPUT') return '';
    if (element.type === 'image') return clean(element.alt);
    if (!CAPTIONED_INPUTS.has(element.type)) return '';
    return clean(element.value) || DEFAULT_CAPTIONS[element.type] || '';
  }

  function valueOf(element) {
    if (element.tagName === 'SELECT') return element.selectedOptions[0]?.text;
    if (element.tagName === 'INPUT' || element.tagName === 'TEXTAREA') {
      // Whether a password is filled in, never the password.
      return element.type === 'password' && element.value ? '***' : element.value;
    }

    // An editable element or an ARIA widget: the value it states, else its text.
    return element.getAttribute('aria-valuetext') || element.getAttribute('aria-valuenow') || element.innerText;
  }

  function stateOf(element) {
    const checked = element.getAttribute('aria-checked');
    const pressed = element.getAttribute('aria-pressed');
    const expanded = element.getAttribute('aria-expanded');
    const states = [];

    if (element.checked || checked === 'true' || element.getAttribute('aria-selected') === 'true') states.push('checked');
    if (element.indeterminate || checked === 'mixed' || pressed === 'mixed') states.push('mixed');
    if (pressed === 'true') states.push('pressed');
    if (element.disabled || element.getAttribute('aria-disabled') === 'true') states.push('disabled');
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

  function control(element, role) {
    const part = { ref: pageTools.ref(element), role, name: accessibleName(element, role) };

    if (VALUE_ROLES.has(role)) {
      const value = clean(valueOf(element));
      if (value) part.value = value.slice(0, MAX_VALUE);
    }

    const state = stateOf(element);
    if (state) part.state = state;

    if (role === 'link') part.href = shortHref(element.href);

    return part;
  }

  // The controls already in the snapshot: a hidden one shows where its label does, and only once.
  const listed = new Set();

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

  // Spaces alone are kept whatever their box: one where a line wraps has no size, yet it still parts
  // the words around it.
  function walkText(node) {
    if (!full && node.data.trim()) {
      const range = node.ownerDocument.createRange();
      range.selectNodeContents(node);
      if (!inView(range.getBoundingClientRect())) return;
    }

    add(node.data);
  }

  // shown is whether the parent's visibility lets its own text show. Visibility is not like display or
  // opacity: a child of a visibility:hidden element can set it back to visible, so it is checked per
  // node rather than ending the walk.
  function walk(node, shown) {
    if (!node) return;
    if (node.nodeType === Node.TEXT_NODE) {
      if (shown) walkText(node);
      return;
    }

    if (node.nodeType !== Node.ELEMENT_NODE || SKIPPED_TAGS.has(node.tagName)) return;

    const element = node;
    const style = getComputedStyle(element);
    const visible = style.visibility === 'visible';
    const box = element.getBoundingClientRect();

    // display:contents draws no box of its own, only its children's, so only they can be checked.
    if (style.display !== 'contents') {
      if (!element.checkVisibility({ opacityProperty: true }) && !drawnByLabel(element)) return;

      // Screen-reader-only text is drawn in a box of a pixel or less with the overflow clipped: a
      // person never sees it, so the model does not read it.
      if (box.width <= 1 && box.height <= 1 && style.overflow !== 'visible') return;
    }

    // A block starts and ends a line; inline boxes and table cells continue the line they are on.
    const display = style.display;
    const isBlock = !display.startsWith('inline') && display !== 'contents' && display !== 'table-cell';
    if (isBlock || element.tagName === 'BR') endLine();
    if (display === 'table-cell') add(' | ');

    const heading = HEADING.exec(element.tagName);
    if (heading) headingMark = '#'.repeat(Number(heading[1])) + ' ';

    // A control is one part, named from its text; anything else is read for its children. A label that
    // stands in for its hidden control shows the control first, then its own words.
    const role = visible && roleOf(element);
    const stands = visible && element.tagName === 'LABEL' && element.control && pageTools.labelFor(element.control) === element ? element.control : null;
    if (stands && !listed.has(stands) && (full || inView(box))) {
      listed.add(stands);
      add(control(stands, roleOf(stands)));
    }

    if (element.tagName === 'IFRAME') {
      if (visible) frame(element, box);
    } else if (role) {
      if (!listed.has(element) && (full || inView(box))) {
        listed.add(element);
        add(control(element, role));
      }
    } else {
      for (const child of pageTools.root(element)?.childNodes || []) walk(child, visible);
      for (const child of element.childNodes) walk(child, visible);
    }

    if (heading) headingMark = '';
    if (isBlock) endLine();
  }

  // frame reads a frame from the same origin in place, its boxes shifted to the page's and clipped to the
  // frame; a frame from another origin is a part for Go to read, and an ad's frame is listed with its
  // address. A captcha's frame is none of these: the snapshot reports it as captcha.
  function frame(element, box) {
    if (element.matches(CAPTCHA_FRAMES)) {
      sawCaptcha = true; // a captcha in a shadow root is not found by the query at the end
      if (!(checkboxes && element.matches(CHECKBOX_FRAMES))) return;
    }

    let inner = null;
    try {
      inner = element.contentDocument;
    } catch {}

    if (inner?.body) {
      const style = getComputedStyle(element);
      const outer = { shift, clip };
      const left = box.left + element.clientLeft + parseFloat(style.paddingLeft);
      const top = box.top + element.clientTop + parseFloat(style.paddingTop);
      shift = { x: shift.x + left, y: shift.y + top };
      clip = {
        top: Math.max(clip.top, shift.y), left: Math.max(clip.left, shift.x),
        bottom: Math.min(clip.bottom, shift.y + element.clientHeight), right: Math.min(clip.right, shift.x + element.clientWidth),
      };
      endLine();
      walk(inner.body, true);
      endLine();
      ({ shift, clip } = outer);
      return;
    }

    if (box.width < MIN_FRAME || box.height < MIN_FRAME || !/^https?:/.test(element.src)) return;
    if (!full && !inView(box)) return;
    endLine();
    if (AD_FRAMES.test(element.src)) add('[frame from another site: ' + element.src.slice(0, MAX_HREF) + ']');
    else current.push({ frame: pageTools.ref(element), src: element.src.slice(0, MAX_HREF) });
    endLine();
  }

  let sawCaptcha = false;
  walk(document.body, true);
  endLine();

  return {
    url: location.href,
    title: document.title,
    lines,
    captcha: sawCaptcha || !!document.querySelector(CAPTCHA_FRAMES) || CHALLENGE_TITLE.test(document.title),
    more: !full && !window.__bfFrame && scrollY + innerHeight < document.documentElement.scrollHeight - 4,
  };
})
