// Tiled layouts: on a wide screen several tabs are shown at once. The page is a few columns, each a stack of tiles, and a tile holds
// one tab or a stack of tabs (a tab strip at its top). The tabs are the same sections as always; this file only moves them into tiles
// and back, so every id stays unique and nothing is copied. A layout is the preset you picked or "my layout" (a preset you changed);
// both are kept in this browser. A layout needs PERCOL pixels of window width per column; in a narrower window the page shows the plain
// tabs until the window is wide enough again (the choice is kept, and the Layout menu, always shown, says so).
(() => {
  "use strict";
  const NX = window.NX, state = NX.state, $ = (id) => document.getElementById(id);
  const KEY = "nx-layout", KEYM = "nx-layout-mine", KEYU = "nx-layouts", KEYH = "nx-layouts-hide", PERCOL = 450, MINC = 240, MINR = 120, MAXC = 6, MAXR = 6, MAXK = 4;
  const PRESETS = {
    wide3: { name: "Wide, 3 columns", cols: [
      { w: 1, rows: [{ tab: "status", h: 1 }, { tab: "schedule", h: 1 }] },
      { w: 1.7, rows: [{ tab: "spectrum", h: 1 }, { tab: "log", h: 2 }] },
      { w: 1, rows: [{ tab: "report", h: 1 }, { tab: "options", h: 1 }] }] },
    instr3: { name: "Instruments, 3 columns", cols: [
      { w: 1, rows: [{ tab: "header", h: 1.1 }, { tab: "status", h: 1 }, { tab: "schedule", h: 1 }] },
      { w: 1.7, rows: [{ tab: "spectrum", h: 1 }, { tab: "log", h: 2 }] },
      { w: 1, rows: [{ tab: "report", h: 1 }, { tab: "options", h: 1 }] }] },
    stack3: { name: "Stacks, 3 columns", cols: [
      { w: 1, rows: [{ tab: "header", h: 1.1 }, { tabs: ["status", "schedule", "database"], h: 2 }] },
      { w: 1.7, rows: [{ tab: "spectrum", h: 1 }, { tab: "log", h: 2 }] },
      { w: 1, rows: [{ tabs: ["report", "options", "syslog"], h: 1 }] }] },
    monlog: { name: "Monitor + Log", cols: [
      { w: 1, rows: [{ tab: "status", h: 1 }, { tab: "spectrum", h: 1 }] },
      { w: 1.6, rows: [{ tab: "log", h: 1 }] }] },
    logrep: { name: "Log + Report", cols: [
      { w: 1.6, rows: [{ tab: "log", h: 1 }] },
      { w: 1, rows: [{ tab: "report", h: 1 }] }] },
    logedit: { name: "Log, Report and text", cols: [
      { w: 1.4, rows: [{ tab: "log", h: 1 }] },
      { w: 1, rows: [{ tab: "report", h: 1 }, { tab: "retext", h: 1.2 }] }] },
    logrev: { name: "Log and Review", cols: [
      { w: 1, rows: [{ tab: "log", h: 1 }] },
      { w: 1.1, rows: [{ tab: "review", h: 1 }] }] },
    logall: { name: "Log, Review and Report", cols: [
      { w: 1.1, rows: [{ tab: "log", h: 1 }] },
      { w: 1.2, rows: [{ tab: "review", h: 1 }] },
      { w: 0.9, rows: [{ tab: "report", h: 1 }, { tab: "retext", h: 1.2 }] }] },
    grid4: { name: "2 × 2", cols: [
      { w: 1, rows: [{ tab: "status", h: 1 }, { tab: "log", h: 1 }] },
      { w: 1, rows: [{ tab: "spectrum", h: 1 }, { tab: "report", h: 1 }] }] },
  };
  const clone = (o) => JSON.parse(JSON.stringify(o));
  const mk = (tag, cls, attrs) => { const e = document.createElement(tag); if (cls) e.className = cls; if (attrs) Object.assign(e, attrs); return e; };
  const num = (x) => typeof x === "number" && isFinite(x) && x > 0;
  // a row is {h, cells: [{tabs, act, w}, ...]}: the tiles side by side in that row of a column (older layouts have rows that are one tile: {h, tabs, act} or {h, tab})
  const cellOk = (r) => (Array.isArray(r.tabs) && r.tabs.length <= 16 && r.tabs.every((t) => typeof t === "string")) || typeof r.tab === "string";
  const rowOk = (r) => num(r.h) && (Array.isArray(r.cells) ? r.cells.length > 0 && r.cells.length <= MAXK && r.cells.every((c) => num(c.w) && cellOk(c)) : cellOk(r));
  const valid = (cols) => Array.isArray(cols) && cols.length > 0 && cols.length <= MAXC && cols.every((c) => num(c.w) && Array.isArray(c.rows) && c.rows.length > 0 && c.rows.length <= MAXR && c.rows.every(rowOk));
  // every row becomes {tabs, act, h}; a tab is in one row at most
  function norm(cols) {
    const seen = new Set();
    const cell = (r, w) => {
      const tabs = (Array.isArray(r.tabs) ? r.tabs : [r.tab]).filter((t) => typeof t === "string" && !seen.has(t) && seen.add(t));
      return { tabs, act: tabs.includes(r.act) ? r.act : tabs[0] || null, w };
    };
    return cols.map((c) => ({ w: c.w, rows: c.rows.map((r) => ({ h: r.h, cells: Array.isArray(r.cells) ? r.cells.map((x) => cell(x, x.w)) : [cell(r, 1)] })) }));
  }
  const preset = (k) => norm(clone(PRESETS[k].cols));
  const eachCell = (f) => S.cols.forEach((c) => c.rows.forEach((r) => r.cells.forEach(f)));

  // the layouts the operator named (kept in this browser), and the built-in ones the operator removed from the menu
  const NAMEMAX = 32;
  function loadU() { try { const j = JSON.parse(localStorage.getItem(KEYU)); return Array.isArray(j) ? j.filter((x) => x && typeof x.name === "string" && x.name && valid(x.cols)).map((x) => ({ name: x.name, cols: norm(x.cols) })) : []; } catch (e) { return []; } }
  function loadH() { try { const j = JSON.parse(localStorage.getItem(KEYH)); return new Set(Array.isArray(j) ? j.filter((k) => PRESETS[k]) : []); } catch (e) { return new Set(); } }
  let U = loadU();
  const H = loadH();
  const saveU = () => { try { localStorage.setItem(KEYU, JSON.stringify(U)); localStorage.setItem(KEYH, JSON.stringify([...H])); } catch (e) { /* private mode */ } };
  const userOf = (name) => U.find((x) => x.name.toLowerCase() === name.toLowerCase());

  function load() {
    try {
      const j = JSON.parse(localStorage.getItem(KEY));
      if (j && typeof j.name === "string" && j.name.startsWith("u:")) {
        const u = userOf(j.name.slice(2));
        if (u) return { name: "u:" + u.name, cols: clone(u.cols) };
        if (valid(j.cols)) return { name: "mine", cols: norm(j.cols) }; // (removed meanwhile: what was on screen stays as my layout)
      }
      if (j && PRESETS[j.name]) return { name: j.name, cols: valid(j.cols) ? norm(j.cols) : preset(j.name) };
      if (j && j.name === "mine" && valid(j.cols)) return { name: "mine", cols: norm(j.cols) };
    } catch (e) { /* none or damaged: plain tabs */ }
    return { name: "tabs" };
  }
  const S = load();
  function mine() { try { const j = JSON.parse(localStorage.getItem(KEYM)); return j && valid(j.cols) ? norm(j.cols) : null; } catch (e) { return null; } }
  function save() {
    try {
      localStorage.setItem(KEY, JSON.stringify(S.name === "tabs" ? { name: "tabs" } : { name: S.name, cols: S.cols }));
      if (S.name === "mine") localStorage.setItem(KEYM, JSON.stringify({ cols: S.cols }));
    } catch (e) { /* private mode */ }
  }

  const secs = {}; // the sections of all tabs, by tab name
  document.querySelectorAll("main > section[id^=tab-]").forEach((s) => { secs[s.id.slice(4)] = s; });
  const mainEl = document.querySelector("main");
  let on = false, root = null, tiles = [], colEls = [], focusT = null, ro = null, rafOn = false, shownPrev = new Set();
  const avail = () => [...document.querySelectorAll("#tabs button[data-tab]")].filter((b) => !b.hidden).map((b) => ({ tab: b.dataset.tab, label: b.textContent }));
  const labelOf = (k) => { const b = document.querySelector(`#tabs button[data-tab="${k}"]`); return b ? b.textContent : k; };

  // a resize of any tile (also while a gutter is dragged) is announced like a window resize: the spectrum, the log list and the
  // other canvases already redraw on that
  function notify() { if (rafOn) return; rafOn = true; requestAnimationFrame(() => { rafOn = false; window.dispatchEvent(new Event("resize")); }); }

  // ---- a small menu (same look as the Log's right-click menu) ----
  const pop = mk("div", "ctx"); pop.setAttribute("role", "menu"); pop.hidden = true; document.body.append(pop);
  let popAnchor = null, closedFor = null, closedAt = 0;
  const popClose = () => { if (!pop.hidden) { pop.hidden = true; pop.replaceChildren(); } };
  function popOpen(anchor, rows) {
    if (closedFor === anchor && performance.now() - closedAt < 400) { closedFor = null; return; } // the click that closed it
    popAnchor = anchor;
    pop.replaceChildren(...rows.map((r) => {
      if (r.sep) return mk("hr");
      const b = mk("button"); b.type = "button"; b.setAttribute("role", "menuitem"); b.disabled = !!r.off; b.title = r.tip || "";
      const a = mk("span"); a.textContent = r.text; const k = mk("span", "k"); k.textContent = r.key || ""; b.append(a, k);
      b.onclick = () => { popClose(); r.fn(); };
      return b;
    }));
    pop.hidden = false;
    const r = anchor.getBoundingClientRect(), w = pop.offsetWidth, h = pop.offsetHeight;
    pop.style.left = Math.max(4, Math.min(r.left, window.innerWidth - w - 4)) + "px";
    pop.style.top = Math.max(4, Math.min(r.bottom + 2, window.innerHeight - h - 4)) + "px";
    const f = pop.querySelector("button:not(:disabled)"); if (f) f.focus({ preventScroll: true });
  }
  document.addEventListener("pointerdown", (e) => { if (!pop.hidden && !pop.contains(e.target)) { closedFor = popAnchor; closedAt = performance.now(); popClose(); } }, true);
  document.addEventListener("keydown", (e) => { if (!pop.hidden && e.key === "Escape") { e.preventDefault(); e.stopPropagation(); popClose(); } }, true);
  window.addEventListener("blur", popClose);

  // ---- the model <-> the page ----
  // what each tile really shows: its tabs that are offered right now and not already in an earlier tile (a tab the tile lists but that
  // is not offered, such as Ephemeris without a position, is kept in the layout and shows up when it is offered again)
  function resolve() {
    const av = new Set(avail().map((a) => a.tab)), used = new Set();
    for (const t of tiles) {
      t.tabs = t.r.tabs.filter((x) => av.has(x) && !used.has(x)); t.tabs.forEach((x) => used.add(x));
      t.act = t.tabs.includes(t.r.act) ? t.r.act : t.tabs[0] || null;
    }
  }

  // the top bar is the Instruments tab: when a tile shows it, the bar leaves the top of the page and sits in that tile
  const hdrBody = $("hdrbody"), hdrHome = $("hdr"), instrBtn = document.querySelector('#tabs button[data-tab="header"]');
  function syncHeader() {
    const inTile = on && tiles.some((t) => t.act === "header");
    const to = inTile ? secs.header : hdrHome;
    if (hdrBody.parentNode !== to) to.append(hdrBody);
    hdrHome.hidden = inTile;
  }

  function updateNav() {
    document.querySelectorAll("#tabs button[data-tab]").forEach((b) => {
      b.classList.toggle("vis", on && tiles.some((t) => t.act === b.dataset.tab));
      b.classList.toggle("on", b.dataset.tab === state.tab);
    });
  }

  function focusTile(t) {
    if (!t) return;
    focusT = t;
    tiles.forEach((x) => x.el.classList.toggle("focus", x === t));
    if (t.act) state.tab = t.act; // the keyboard shortcuts of the Log and the Report act on the tab of the tile you last used
    updateNav();
  }

  function renderHead(t) {
    t.strip.replaceChildren(...t.tabs.map((k) => {
      const it = mk("div", "tabitem" + (k === t.act ? " on" : "")), b = mk("button", "tabbtn"), x = mk("button", "tabx");
      b.type = "button"; b.textContent = labelOf(k); b.title = "Show " + labelOf(k) + " in this tile.\nDrag to move it within the tile or into another tile.";
      b.onclick = () => { if (performance.now() - dragEnd > 80) pickTab(t, k); };
      b.addEventListener("pointerdown", (e) => dragTab(e, t, k, it));
      x.type = "button"; x.textContent = "×"; x.title = "Take " + labelOf(k) + " out of this tile (the + button or the tab bar brings it back)"; x.setAttribute("aria-label", "Remove " + labelOf(k));
      x.onclick = (e) => { e.stopPropagation(); removeTab(t, k); };
      it.append(b, x);
      return it;
    }));
    const on_ = t.strip.querySelector(".tabitem.on"); if (on_) on_.scrollIntoView({ block: "nearest", inline: "nearest" });
    t.empty.hidden = !!t.act;
  }

  // make the page match the model: each tile shows its active tab; the other tabs wait, hidden, in <main>
  function sync() {
    resolve();
    const want = new Set(tiles.map((t) => t.act).filter(Boolean));
    for (const k in secs) if (!want.has(k)) { secs[k].hidden = true; if (secs[k].parentNode !== mainEl) mainEl.append(secs[k]); }
    for (const t of tiles) if (t.act) { const s = secs[t.act]; s.hidden = false; if (s.parentNode !== t.body) t.body.insertBefore(s, t.empty); }
    tiles.forEach(renderHead);
    if (focusT && focusT.act) state.tab = focusT.act; // (before the tab bar is drawn from it)
    syncHeader(); updateNav();
    const fresh = [...want].filter((k) => !shownPrev.has(k));
    shownPrev = want;
    fresh.forEach((k) => NX.activate(k));
    notify();
  }

  // ---- editing: a preset that is changed becomes "my layout" (the presets themselves stay as they are) ----
  function touch() { if (S.name !== "mine") { S.name = "mine"; menuSync(); } save(); }
  const hasVisible = (r) => { const av = new Set(avail().map((a) => a.tab)); return r.tabs.some((x) => av.has(x)); };

  function pickTab(t, k) { t.r.act = k; save(); focusTile(t); sync(); }

  function addTab(t, k) { // a tab is in one tile only: it moves here from the tile that had it
    const from = tiles.find((x) => x !== t && x.r.tabs.includes(k));
    eachCell((r) => { if (r !== t.r) r.tabs = r.tabs.filter((x) => x !== k); });
    if (!t.r.tabs.includes(k)) t.r.tabs.push(k);
    t.r.act = k;
    touch();
    if (from && !hasVisible(from.r) && tiles.length > 1) { dropRow(from); build(t.r); } else { focusTile(t); sync(); }
  }

  function removeTab(t, k) {
    t.r.tabs = t.r.tabs.filter((x) => x !== k);
    if (t.r.act === k) t.r.act = null;
    touch();
    if (!hasVisible(t.r) && tiles.length > 1) { dropRow(t); build(); } else sync();
  }

  // ---- drag a tab title: to another place in its tile, or into another tile (the tab is in one tile only) ----
  let dragEnd = 0;
  // the tile under the point, and where a dropped tab would go: over the tile's header (its tab strip) at the place under the pointer
  // (0..number of tabs); over the rest of the tile, at the end. Over the body of the tile the tab comes from: nowhere (nothing changes).
  function dropAt(x, y, from) {
    for (const t of tiles) {
      const r = t.el.getBoundingClientRect();
      if (x < r.left || x > r.right || y < r.top || y > r.bottom) continue;
      const items = [...t.strip.children], hr = t.el.firstElementChild.getBoundingClientRect(), inHead = y <= hr.bottom;
      if (!inHead) return t === from ? null : { t, idx: items.length, head: false };
      let idx = items.length;
      for (let i = 0; i < items.length; i++) { const q = items[i].getBoundingClientRect(); if (x < q.left + q.width / 2) { idx = i; break; } }
      return { t, idx, head: true };
    }
    return null;
  }
  function dragTab(e, t, k, item) {
    if (e.button !== 0) return;
    const x0 = e.clientX, y0 = e.clientY;
    let on = false, tgt = null;
    const clear = () => {
      document.body.classList.remove("tabmoving");
      tiles.forEach((x) => { x.el.classList.remove("dropin"); [...x.strip.children].forEach((i) => i.classList.remove("dropl", "dropr", "dragging")); });
    };
    const mark = () => {
      clear(); if (!on) return;
      document.body.classList.add("tabmoving"); item.classList.add("dragging");
      if (!tgt) return;
      tgt.t.el.classList.add("dropin");
      const items = [...tgt.t.strip.children];
      if (!tgt.head) return;
      if (tgt.idx < items.length) items[tgt.idx].classList.add("dropl"); else if (items.length) items[items.length - 1].classList.add("dropr");
    };
    const mv = (m) => {
      if (!on && Math.hypot(m.clientX - x0, m.clientY - y0) < 6) return;
      on = true; tgt = dropAt(m.clientX, m.clientY, t); mark();
    };
    const end = (m, cancel) => {
      document.removeEventListener("pointermove", mv); document.removeEventListener("pointerup", up); document.removeEventListener("pointercancel", cx); document.removeEventListener("keydown", esc, true);
      const was = on, to = tgt; on = false; clear();
      if (was) dragEnd = performance.now();
      if (was && !cancel && to) moveTab(k, to.t, to.idx);
    };
    const up = (m) => end(m, false), cx = (m) => end(m, true);
    const esc = (m) => { if (m.key === "Escape") { m.stopPropagation(); end(m, true); } };
    document.addEventListener("pointermove", mv); document.addEventListener("pointerup", up); document.addEventListener("pointercancel", cx); document.addEventListener("keydown", esc, true);
  }
  // put tab k into tile t before the idx-th tab it shows (idx counts the tabs as they are now, k included when it is in this tile)
  function moveTab(k, t, idx) {
    const vis = t.tabs.slice(), at = vis.indexOf(k);
    const rest = vis.filter((x) => x !== k), p = idx - (at >= 0 && at < idx ? 1 : 0), ref = rest[p]; // (undefined: after the last)
    const sameBefore = t.r.tabs.join();
    const from = tiles.find((x) => x !== t && x.r.tabs.includes(k));
    eachCell((r) => { r.tabs = r.tabs.filter((x) => x !== k); });
    t.r.tabs.splice(ref ? t.r.tabs.indexOf(ref) : t.r.tabs.length, 0, k);
    const changed = from || t.r.tabs.join() !== sameBefore;
    t.r.act = k;
    if (!changed) { save(); focusTile(t); sync(); return; } // (dropped where it was: it only becomes the shown tab)
    touch();
    if (from && !hasVisible(from.r) && tiles.length > 1) { dropRow(from); build(t.r); } else { focusTile(t); sync(); }
  }

  function dropRow(t) { // (takes a tile out of the layout; an emptied row and an emptied column go too)
    const c = S.cols[t.ci], row = c.rows[t.ri];
    row.cells.splice(t.cj, 1);
    if (!row.cells.length) c.rows.splice(t.ri, 1);
    if (!c.rows.length) S.cols.splice(t.ci, 1);
  }

  function addRowBelow(t) {
    const c = S.cols[t.ci]; if (c.rows.length >= MAXR) return;
    const h = t.row.h / 2, r = { tabs: [], act: null, w: 1 }; t.row.h = h; c.rows.splice(t.ri + 1, 0, { h, cells: [r] });
    touch(); build(r);
  }
  function addTileRight(t) { // a new tile in the same row, to the right of this one
    const row = t.row; if (row.cells.length >= MAXK) return;
    const w = t.r.w / 2, r = { tabs: [], act: null, w }; t.r.w = w; row.cells.splice(t.cj + 1, 0, r);
    touch(); build(r);
  }
  function addColRight(t) {
    if (S.cols.length >= MAXC) return;
    const c = S.cols[t.ci], w = c.w / 2, r = { tabs: [], act: null, w: 1 }; c.w = w; S.cols.splice(t.ci + 1, 0, { w, rows: [{ h: 1, cells: [r] }] });
    touch(); build(r);
  }
  function closeTile(t) { if (tiles.length < 2) return; dropRow(t); touch(); build(); }
  function equalize() { S.cols.forEach((c) => { c.w = 1; c.rows.forEach((r) => { r.h = 1; r.cells.forEach((x) => { x.w = 1; }); }); }); touch(); colEls.forEach((e) => { e.style.flexGrow = 1; }); tiles.forEach((t) => { t.el.style.flexGrow = 1; t.rowEl.style.flexGrow = 1; }); }

  function plusMenu(t) {
    const rows = avail().filter((a) => !t.tabs.includes(a.tab)).map((a) => {
      const elsewhere = tiles.some((x) => x !== t && x.tabs.includes(a.tab));
      return { text: a.label, key: elsewhere ? "from another tile" : "", fn: () => addTab(t, a.tab) };
    });
    if (!rows.length) rows.push({ text: "Every tab is in this tile", off: true });
    return rows;
  }
  function tileMenu(t) {
    return [
      { text: "Add a tile below", off: S.cols[t.ci].rows.length >= MAXR, fn: () => addRowBelow(t) },
      { text: "Add a tile to the right", off: t.row.cells.length >= MAXK, tip: "Splits this row: a new tile beside this one", fn: () => addTileRight(t) },
      { text: "Add a full-height column to the right", off: S.cols.length >= MAXC, fn: () => addColRight(t) },
      { text: "Close this tile", off: tiles.length < 2, tip: "Its tabs wait; the + button or the tab bar brings them back", fn: () => closeTile(t) },
      { sep: true },
      { text: "Equal sizes", fn: equalize },
      { sep: true },
      { text: "Save this layout as\u2026", fn: saveAs },
    ];
  }

  // ---- gutters: drag to give one neighbour more room (the weights are kept as ratios, so a resized window keeps the proportions) ----
  function gutter(kind, ci, ri, cj) {
    const g = mk("div", "gut " + (kind === "c" ? "v" : kind));
    g.title = "Drag to resize. Double-click: share the space of the two neighbours equally.";
    g.setAttribute("role", "separator");
    const pair = () => {
      const v = kind === "v";
      if (kind === "c") { const row = S.cols[ci].rows[ri]; return [{ el: tiles.find((t) => t.ci === ci && t.ri === ri && t.cj === cj - 1).el, o: row.cells[cj - 1], k: "w" }, { el: tiles.find((t) => t.ci === ci && t.ri === ri && t.cj === cj).el, o: row.cells[cj], k: "w" }]; }
      return v ? [{ el: colEls[ci - 1], o: S.cols[ci - 1], k: "w" }, { el: colEls[ci], o: S.cols[ci], k: "w" }]
        : [{ el: tiles.find((t) => t.ci === ci && t.ri === ri - 1).rowEl, o: S.cols[ci].rows[ri - 1], k: "h" }, { el: tiles.find((t) => t.ci === ci && t.ri === ri).rowEl, o: S.cols[ci].rows[ri], k: "h" }];
    };
    g.onpointerdown = (e) => {
      if (e.button) return;
      e.preventDefault();
      const v = kind !== "h", [A, B] = pair();
      const px = (x) => (v ? x.el.offsetWidth : x.el.offsetHeight), a0 = px(A), b0 = px(B), min = v ? MINC : MINR, wsum = A.o[A.k] + B.o[B.k], start = v ? e.clientX : e.clientY;
      if (a0 + b0 < 2 * min) return;
      g.setPointerCapture(e.pointerId); g.classList.add("drag");
      let moved = false;
      const move = (m) => {
        const a = Math.max(min, Math.min(a0 + b0 - min, a0 + ((v ? m.clientX : m.clientY) - start)));
        A.o[A.k] = wsum * a / (a0 + b0); B.o[B.k] = wsum - A.o[A.k];
        A.el.style.flexGrow = A.o[A.k]; B.el.style.flexGrow = B.o[B.k]; moved = true;
      };
      const up = () => { g.classList.remove("drag"); g.removeEventListener("pointermove", move); g.removeEventListener("pointerup", up); g.removeEventListener("pointercancel", up); if (moved) touch(); };
      g.addEventListener("pointermove", move); g.addEventListener("pointerup", up); g.addEventListener("pointercancel", up);
    };
    g.ondblclick = () => { const [A, B] = pair(), s = A.o[A.k] + B.o[B.k]; A.o[A.k] = B.o[B.k] = s / 2; A.el.style.flexGrow = B.el.style.flexGrow = s / 2; touch(); };
    return g;
  }

  // flex-grow values that add up to less than 1 fill only that fraction of the space, so after splits and closings the weights are scaled
  // to add up to the number of tiles in the column (and the number of columns); the proportions stay
  function fit() {
    const ws = S.cols.reduce((a, c) => a + c.w, 0);
    S.cols.forEach((c) => { c.w *= S.cols.length / ws; const hs = c.rows.reduce((a, r) => a + r.h, 0); c.rows.forEach((r) => { r.h *= c.rows.length / hs; const ks = r.cells.reduce((a, x) => a + x.w, 0); r.cells.forEach((x) => { x.w *= r.cells.length / ks; }); }); });
  }

  // the whole grid again (a preset was chosen, or a tile was added or closed); focusRow: the row to focus afterwards
  function build(focusRow) {
    fit();
    const had = focusRow || (focusT && focusT.r);
    if (ro) { ro.disconnect(); ro = null; }
    // moving a section to another place in the page resets the scroll position of the lists inside it (the Log, the Report...):
    // note where they were and put them back
    const scrolled = [];
    for (const k in secs) [secs[k], ...secs[k].querySelectorAll("*")].forEach((e) => { if (e.scrollTop > 0 || e.scrollLeft > 0) scrolled.push([e, e.scrollTop, e.scrollLeft]); });
    if (root) root.remove();
    root = mk("div"); root.id = "tiles"; tiles = []; colEls = [];
    S.cols.forEach((c, ci) => {
      if (ci) root.append(gutter("v", ci));
      const col = mk("div", "tcol"); col.style.flexGrow = c.w; colEls.push(col);
      c.rows.forEach((row, ri) => {
        if (ri) col.append(gutter("h", ci, ri));
        const rowEl = mk("div", "trow"); rowEl.style.flexGrow = row.h; col.append(rowEl);
        row.cells.forEach((r, cj) => {
        if (cj) rowEl.append(gutter("c", ci, ri, cj));
        const el = mk("div", "tile"), head = mk("div", "tilehead"), strip = mk("div", "tilestrip"), btns = mk("div", "tilebtns"), body = mk("div", "tilebody");
        const plus = mk("button", "tilebtn"), more = mk("button", "tilebtn"), empty = mk("div", "tileempty");
        plus.type = more.type = "button"; plus.textContent = "+"; more.textContent = "⋮";
        plus.title = "Add a tab to this tile"; more.title = "Tiles: add, close, equal sizes"; plus.setAttribute("aria-label", "Add a tab to this tile"); more.setAttribute("aria-label", "Tile menu");
        empty.textContent = "Empty tile. Add a tab with the + button, or close the tile in the ⋮ menu.";
        el.style.flexGrow = r.w;
        btns.append(plus, more); head.append(strip, btns); body.append(empty); el.append(head, body); rowEl.append(el);
        const t = { el, rowEl, strip, body, empty, c, row, r, ci, ri, cj, tabs: [], act: null };
        plus.onclick = () => popOpen(plus, plusMenu(t));
        more.onclick = () => popOpen(more, tileMenu(t));
        el.addEventListener("pointerdown", () => { if (focusT !== t) focusTile(t); }, true);
        el.addEventListener("focusin", () => { if (focusT !== t) focusTile(t); });
        tiles.push(t);
        });
      });
      root.append(col);
    });
    mainEl.append(root);
    focusT = tiles.find((t) => t.r === had) || null;
    resolve(); focusTile(focusT || tiles.find((t) => t.act === state.tab) || tiles[0]);
    sync();
    scrolled.forEach(([e, top, left]) => { if (e.isConnected && e.clientHeight > 0) { e.scrollTop = top; e.scrollLeft = left; } });
    ro = new ResizeObserver(notify); tiles.forEach((t) => ro.observe(t.body));
  }

  function enter() {
    on = true; document.body.classList.add("tiled"); instrBtn.hidden = false; shownPrev = new Set(); focusT = null;
    build();
  }
  function leave() {
    const keep = state.tab;
    if (ro) { ro.disconnect(); ro = null; }
    for (const k in secs) { secs[k].hidden = true; if (secs[k].parentNode !== mainEl) mainEl.append(secs[k]); }
    if (root) root.remove();
    root = null; tiles = []; colEls = []; focusT = null; shownPrev = new Set();
    on = false; document.body.classList.remove("tiled"); instrBtn.hidden = true; syncHeader();
    const av = avail().map((a) => a.tab);
    if (!av.includes(keep)) state.tab = "status";
    mainEl.querySelectorAll(":scope > section").forEach((s) => { s.hidden = s.id !== "tab-" + state.tab; });
    updateNav(); NX.activate(state.tab); notify();
  }

  // ---- the layout menu in the tab bar ----
  const menu = mk("select", "presel layoutsel"); menu.id = "layoutsel";
  menu.setAttribute("aria-label", "Layout");
  // the window width a layout needs: PERCOL pixels per column (0 for the plain tabs)
  const needOf = (cols) => (cols && cols.length ? cols.length * PERCOL : 0);
  function colsOf(v) {
    if (v === "tabs") return null;
    if (v === "mine") return v === S.name && S.cols ? S.cols : mine();
    if (v.startsWith("u:")) { const u = userOf(v.slice(2)); return u ? u.cols : null; }
    return PRESETS[v] ? PRESETS[v].cols : null;
  }
  const fits = (cols) => window.innerWidth >= needOf(cols);
  // the menu says whether the chosen layout is on screen or waits for a wider window; it never hides and keeps its size
  function menuTip() {
    const need = needOf(S.name === "tabs" ? null : S.cols), w = window.innerWidth;
    const narrow = need > 0 && w < need;
    menu.classList.toggle("narrow", narrow);
    menu.title = (narrow ? "This window is " + w + " pixels wide; the chosen layout needs " + need + " (" + PERCOL + " per column), so the page shows the tabs until the window is wider (or zoomed out).\n\n" : "")
      + "Layout: one tab at a time, or several tabs side by side (" + PERCOL + " pixels of window width per column).\nThe + and \u22ee buttons of a tile change a layout; the result is \"my layout\".\nUse \"Save this layout as\u2026\" to give a layout a name, \"Delete a layout\u2026\" to remove one.";
  }
  function menuSync() {
    menu.replaceChildren();
    const add = (v, t) => {
      const o = mk("option"); o.value = v;
      const need = needOf(colsOf(v));
      o.textContent = "Layout: " + t + (need > window.innerWidth ? "  (needs " + need + " px)" : "");
      menu.append(o);
    };
    add("tabs", "tabs");
    for (const k of Object.keys(PRESETS)) if (!H.has(k) || S.name === k) add(k, PRESETS[k].name);
    for (const u of U) add("u:" + u.name, u.name);
    if (S.name === "mine" || mine()) add("mine", "my layout");
    const act = (v, t) => { const o = mk("option"); o.value = v; o.textContent = t; menu.append(o); };
    const sep = mk("option"); sep.disabled = true; sep.textContent = "\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500"; menu.append(sep);
    act("@save", "Save this layout as\u2026"); act("@del", "Delete a layout\u2026");
    menu.value = S.name;
    menuTip();
  }
  menuSync();
  { const help = $("helplink"); help.parentNode.insertBefore(menu, help); }
  // a tab whose label is cut short in a narrow window still names itself on hover
  $("tabs").querySelectorAll(":scope > button").forEach((b) => { if (!b.title) b.title = b.textContent.trim(); });
  // The tab bar must always show the Layout menu and Help. Its width depends on the window, on the layout (the plain tabs
  // sit in a narrower column) and on which tabs are shown, so it measures itself: at full size, then with tighter tabs and a
  // narrower menu (t1, t2); only if that is still too wide do the tab labels give way (cut short with "…").
  const nav = $("tabs");
  function fitTabs() {
    const vis = () => [...nav.children].filter((c) => !c.hidden && getComputedStyle(c).display !== "none");
    const room = () => { const r = nav.getBoundingClientRect(), cs = getComputedStyle(nav); return r.right - parseFloat(cs.paddingRight); };
    const over = () => { const k = vis(); return k.length && k[k.length - 1].getBoundingClientRect().right > room() + 0.5; };
    nav.classList.remove("wrap");
    nav.classList.add("measure");
    let fit = false;
    for (const cls of ["", "t1", "t2"]) {
      nav.classList.remove("t1", "t2");
      if (cls) nav.classList.add(cls);
      if ((fit = !over())) break;
    }
    nav.classList.remove("measure");
    if (!fit) nav.classList.add("wrap"); // still too wide: the tabs go on two rows (whole labels), the menu and Help at the end
  }
  let fitQ = 0;
  const fitSoon = () => { if (!fitQ) fitQ = requestAnimationFrame(() => { fitQ = 0; fitTabs(); }); };
  window.addEventListener("resize", fitSoon);
  new ResizeObserver(fitSoon).observe(nav);
  new MutationObserver(fitSoon).observe(nav, { subtree: true, attributes: true, attributeFilter: ["hidden"], childList: true, characterData: true });
  if (document.fonts) document.fonts.ready.then(fitSoon);
  fitSoon();
  menu.onchange = () => {
    const v = menu.value; menu.blur();
    if (v[0] === "@") { menu.value = S.name; if (v === "@save") saveAs(); else deleteMenu(); return; }
    if (v === "tabs") { S.name = "tabs"; delete S.cols; }
    else if (v === "mine") { S.name = "mine"; S.cols = mine() || preset("wide3"); }
    else if (v.startsWith("u:")) { const u = userOf(v.slice(2)); if (!u) { menuSync(); return; } S.name = v; S.cols = clone(u.cols); }
    else { S.name = v; S.cols = preset(v); }
    save(); apply();
  };

  // ---- naming the layout on screen, and removing layouts from the menu ----
  // A changed layout is "my layout" (a working copy); Save as gives it a name of its own, which then stays in the menu as it was saved
  // until it is saved again under the same name.
  function saveAs() {
    if (!on || S.name === "tabs" || !S.cols) { alert("There is no tiled layout to save: choose one in the Layout menu first, or change one with the + and \u22ee buttons."); return; }
    let n = prompt("Name for this layout (it is kept in this browser):", S.name.startsWith("u:") ? S.name.slice(2) : "");
    if (n === null) return;
    n = n.trim().replace(/\s+/g, " ");
    if (!n) return;
    if (n.length > NAMEMAX) { alert("The name can be at most " + NAMEMAX + " characters."); return; }
    const low = n.toLowerCase();
    if (low === "tabs" || low === "my layout" || Object.values(PRESETS).some((p) => p.name.toLowerCase() === low)) { alert("\u201c" + n + "\u201d is the name of a built-in choice. Please use another name."); return; }
    const old = userOf(n);
    if (old && !confirm("Replace the saved layout \u201c" + old.name + "\u201d?")) return;
    if (old) { old.name = n; old.cols = clone(S.cols); } else U.push({ name: n, cols: clone(S.cols) });
    S.name = "u:" + n; saveU(); save(); menuSync();
  }
  function deleteMenu() {
    const rows = [];
    for (const u of U) rows.push({ text: "Delete \u201c" + u.name + "\u201d", tip: "A layout you saved", fn: () => { if (confirm("Delete the saved layout \u201c" + u.name + "\u201d?")) removeUser(u.name); } });
    if (mine()) rows.push({ text: "Delete \u201cmy layout\u201d", tip: "The working copy", fn: () => { if (confirm("Delete \u201cmy layout\u201d?")) removeMine(); } });
    if (rows.length) rows.push({ sep: true });
    for (const k of Object.keys(PRESETS)) if (!H.has(k)) rows.push({ text: "Remove \u201c" + PRESETS[k].name + "\u201d", tip: "Built in: it only leaves the menu, and \u201cRestore built-in layouts\u201d brings it back", fn: () => { H.add(k); saveU(); menuSync(); } });
    if (H.size) { rows.push({ sep: true }); rows.push({ text: "Restore built-in layouts", fn: () => { H.clear(); saveU(); menuSync(); } }); }
    popOpen(menu, rows);
  }
  function removeUser(name) {
    const was = S.name === "u:" + userOf(name).name;
    U = U.filter((x) => x.name.toLowerCase() !== name.toLowerCase());
    saveU();
    if (was) S.name = "mine"; // what is on screen stays, as my layout
    save(); menuSync();
  }
  function removeMine() {
    try { localStorage.removeItem(KEYM); } catch (e) { /* private mode */ }
    if (S.name === "mine") { S.name = "tabs"; delete S.cols; save(); menuSync(); apply(); return; }
    menuSync();
  }

  function apply() {
    const want = S.name !== "tabs" && !!S.cols && fits(S.cols);
    if (want && on) build(); else if (want) enter(); else if (on) leave();
    menuTip();
  }
  // on a resize: the layout comes or goes when the window crosses what it needs, and the menu's notes follow the width
  let lastW = window.innerWidth;
  window.addEventListener("resize", () => {
    const w = window.innerWidth;
    const crossed = (c) => c && c.length && (lastW >= needOf(c)) !== (w >= needOf(c));
    const relabel = [...menu.options].some((o) => o.value && o.value[0] !== "@" && crossed(colsOf(o.value)));
    lastW = w;
    if (relabel) { const v = menu.value; menuSync(); menu.value = v; }
    if ((S.name !== "tabs" && !!S.cols && fits(S.cols)) !== on) apply(); else menuTip();
  });

  // a tab that appears or disappears (the Ephemeris tab needs the receiver position) changes what every tile can show
  let mt = 0;
  new MutationObserver(() => { clearTimeout(mt); mt = setTimeout(() => { if (on) sync(); }, 60); })
    .observe($("tabs"), { subtree: true, attributes: true, attributeFilter: ["hidden"] });

  NX.layout = {
    active: () => on,
    visible: (t) => on && tiles.some((x) => x.act === t),
    show: (k) => {
      const tile = tiles.find((x) => x.tabs.includes(k));
      if (tile) pickTab(tile, k); else addTab(focusT || tiles[0], k); // a tab that is in no tile joins the stack of the tile used last
    },
  };
  apply();
})();
