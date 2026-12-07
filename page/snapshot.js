// The page snapshot, run in the isolated world: the page's visible text in reading order, as lines of
// strings and controls ({ref, role, name, value, state, href}). Hidden content (display, visibility,
// opacity, zero-size clipped boxes such as sr-only text) never appears. Refs stay the same for an
// element as long as the document lives (PG.ref).
(scope => {
  const ref = PG.ref;
  const clean = s => (s || '').replace(/\s+/g, ' ').trim();
  const W = innerWidth, H = innerHeight;
  const inView = r => r.bottom > 0 && r.top < H && r.right > 0 && r.left < W;
  const ROLES = /^(button|link|checkbox|radio|tab|menuitem|menuitemcheckbox|menuitemradio|option|switch|textbox|searchbox|combobox|slider|spinbutton|treeitem)$/;
  const INPUT = { checkbox: 'checkbox', radio: 'radio', submit: 'button', button: 'button', reset: 'button', image: 'button', range: 'slider', file: 'file', search: 'searchbox' };
  const role = el => {
    const r = el.getAttribute('role');
    if (r && ROLES.test(r)) return r;
    switch (el.tagName) {
      case 'A': return el.hasAttribute('href') ? 'link' : null;
      case 'BUTTON': case 'SUMMARY': return 'button';
      case 'SELECT': return 'combobox';
      case 'TEXTAREA': return 'textbox';
      case 'INPUT': return el.type === 'hidden' ? null : INPUT[el.type] || 'textbox';
    }
    if (el.isContentEditable && !el.parentElement?.isContentEditable) return 'textbox';
    return el.hasAttribute('onclick') || el.getAttribute('tabindex') === '0' ? 'clickable' : null;
  };
  const byIds = ids => clean((ids || '').split(/\s+/).map(id => id && document.getElementById(id)?.innerText).join(' '));
  // A label's own words, without the text of the control it wraps (a select's options).
  const labelText = l => clean(l && [...l.childNodes].filter(n => !(n.nodeType === 1 && /^(SELECT|INPUT|TEXTAREA|BUTTON)$/.test(n.tagName))).map(n => n.textContent).join(' '));
  const name = el => (clean(el.getAttribute('aria-label')) || byIds(el.getAttribute('aria-labelledby')) || labelText(el.labels?.[0])
    || clean(el.innerText) || clean(el.querySelector('img[alt]')?.alt) || clean(el.querySelector('[title]')?.title) || clean(el.placeholder) || clean(el.title)
    || (/^(submit|button|reset)$/.test(el.type) ? clean(el.value) : '')).slice(0, 100);
  const short = u => { try { const x = new URL(u); return (x.origin === location.origin ? x.pathname + x.search : x.href).slice(0, 120); } catch { return ''; } };
  const control = (el, r) => {
    const c = { ref: ref(el), role: r, name: name(el) };
    if (/^(textbox|searchbox|combobox|slider|spinbutton)$/.test(r)) {
      let v = el.tagName === 'SELECT' ? el.selectedOptions[0]?.text : el.isContentEditable ? el.innerText : el.value;
      if (el.type === 'password' && v) v = '***';
      if (v = clean(v)) c.value = v.slice(0, 100);
    }
    const st = [];
    if (el.checked || el.getAttribute('aria-checked') === 'true' || el.getAttribute('aria-selected') === 'true') st.push('checked');
    if (el.disabled || el.getAttribute('aria-disabled') === 'true') st.push('disabled');
    const ex = el.getAttribute('aria-expanded'); if (ex) st.push(ex === 'true' ? 'expanded' : 'collapsed');
    if (st.length) c.state = st.join(' ');
    if (r === 'link') c.href = short(el.href);
    return c;
  };
  const lines = []; let cur = [];
  const put = x => { if (typeof x === 'string' && typeof cur[cur.length - 1] === 'string') cur[cur.length - 1] += x; else cur.push(x); };
  const flush = () => {
    const l = cur.map(x => typeof x === 'string' ? x.replace(/\s+/g, ' ') : x);
    if (typeof l[0] === 'string') l[0] = l[0].replace(/^[\s|]+/, '');
    if (typeof l[l.length - 1] === 'string') l[l.length - 1] = l[l.length - 1].replace(/[\s|]+$/, '');
    const kept = l.filter(x => x !== '');
    if (kept.length && !(kept.length === 1 && typeof kept[0] === 'string' && /^[\s|]*$/.test(kept[0]))) lines.push(kept);
    cur = [];
  };
  const SKIP = /^(SCRIPT|STYLE|NOSCRIPT|TEMPLATE|HEAD|IFRAME|svg|OPTION)$/;
  const walk = n => {
    if (n.nodeType === 3) {
      if (scope === 'view') { const rg = document.createRange(); rg.selectNodeContents(n); if (!inView(rg.getBoundingClientRect())) return; }
      put(n.data); return;
    }
    if (n.nodeType !== 1 || SKIP.test(n.tagName)) return;
    const el = n;
    if (!el.checkVisibility({ opacityProperty: true, visibilityProperty: true })) return;
    const cs = getComputedStyle(el), rect = el.getBoundingClientRect();
    if (rect.width <= 1 && rect.height <= 1 && cs.overflow !== 'visible') return;
    const d = cs.display, block = !d.startsWith('inline') && d !== 'contents' && d !== 'table-cell';
    if (block || el.tagName === 'BR') flush();
    if (d === 'table-cell') put(' | ');
    const h = /^H([1-6])$/.exec(el.tagName); if (h) put('#'.repeat(+h[1]) + ' ');
    const r = role(el);
    if (r) { if (scope !== 'view' || inView(rect)) put(control(el, r)); }
    else { for (const c of el.shadowRoot?.childNodes || []) walk(c); for (const c of el.childNodes) walk(c); }
    if (block) flush();
  };
  walk(document.body); flush();
  const captcha = document.querySelector('iframe[src*="recaptcha"],iframe[src*="hcaptcha"],iframe[src*="challenges.cloudflare"],iframe[src*="arkoselabs"],iframe[src*="captcha"]') || /^Just a moment/.test(document.title);
  return { url: location.href, title: document.title, lines, captcha: !!captcha, more: scope === 'view' && scrollY + innerHeight < document.documentElement.scrollHeight - 4 };
})
