"use strict";
// Log tab: filters, record grid, record text, manual B1 / NAVAREA override, delete, shift reverser.
(() => {
  const NX = window.NX, $ = NX.$, el = NX.el, api = NX.api;
  const CH = 100, ROW = 22, HDR = 26; // fetch chunk size, row height and header height in pixels
  const L = { top: 0, total: 0, all: 0, cache: new Map(), chunks: new Set(), gen: 0, sel: new Set(), selId: 0, anchor: -1, rec: null, loaded: false, timer: 0, q: "", hid0: 0, la: 0, lt: 0, dir: 1, end: false, scope: null };
  const admin = () => NX.state.role === "admin";
  const sc = $("logscroll");

  // Channel, Frequency, NAVAREA, ID letter and Kind: a row of check boxes each (ALL / CLEAR buttons). The hidden input f-rcv / f-freq / f-area / f-b1 / f-kind holds the checked ones as a
  // list ("1,4,7"), or "" when all are checked (= no filter). Nothing checked would match nothing: it turns into "all" when the user leaves the group.
  const PICK = { rcv: ["1", "2", "3", "4"], kind: ["message", "incomplete", "fragment"], freq: ["518", "490", "486", "424", "4209.5"], area: Array.from({ length: 21 }, (_, i) => String(i + 1)), b1: [..."ABCDEFGHIJKLMNOPQRSTUVWXYZ?"] };
  const pickBoxes = (k) => [...document.querySelectorAll(`#p-${k} .pickboxes input`)];
  const pickRead = (k) => { const b = pickBoxes(k), on = b.filter((x) => x.checked).map((x) => x.value); $("f-" + k).value = on.length === b.length || on.length === 0 ? "" : on.join(","); };
  const setPick = (k, v) => { // v: "" = all, else a comma list
    const set = new Set(String(v).split(",").filter(Boolean));
    for (const x of pickBoxes(k)) x.checked = set.size === 0 || set.has(x.value);
    $("p-" + k).classList.remove("empty"); pickRead(k);
  };
  for (const k of ["rcv", "freq", "area", "b1", "kind"]) {
    const box = document.querySelector(`#p-${k} .pickboxes`);
    for (const c of PICK[k]) { const l = document.createElement("label"), x = document.createElement("input"); x.type = "checkbox"; x.value = c; x.checked = true; l.append(x, c); box.appendChild(l); }
    const grp = $("p-" + k), fire = () => { pickRead(k); $("f-" + k).dispatchEvent(new Event("input", { bubbles: true })); };
    box.addEventListener("change", () => { grp.classList.remove("empty"); fire(); });
    grp.querySelectorAll(".pickbtns button").forEach((b) => { b.onclick = () => { for (const x of pickBoxes(k)) x.checked = b.dataset.all === "1"; grp.classList.toggle("empty", b.dataset.all !== "1"); fire(); }; });
    grp.addEventListener("focusout", (e) => { if (!grp.contains(e.relatedTarget)) fixEmpty(k); });
  }
  function fixEmpty(k) { if (pickBoxes(k).every((x) => !x.checked)) { for (const x of pickBoxes(k)) x.checked = true; $("p-" + k).classList.remove("empty"); pickRead(k); $("f-" + k).dispatchEvent(new Event("input", { bubbles: true })); } }

  const ids = ["freq", "rcv", "area", "b1", "kind", "text", "from", "fromt", "to", "tot", "kmin", "kmax"];
  // dates are typed and shown as yyyy-mm-dd (like the UTC column) with a calendar button for picking
  const isoOk = (v) => /^\d{4}-\d{2}-\d{2}$/.test(v) && !isNaN(Date.parse(v + "T00:00:00Z")) && new Date(v + "T00:00:00Z").toISOString().slice(0, 10) === v;
  // From / To: a date (calendar button) and an optional time of day, hh:mm (24 hours, UTC). Without a time From is the start and
  // To the end of the day. The four boxes are remembered between visits.
  const tmOk = (v) => /^([01]\d|2[0-3]):[0-5]\d$/.test(v);
  const KEEP = "nx-log-";
  // the two ends of the date range: the date and time boxes, and the selects that make either relative (today-1, sunset-1h).
  // UTC: the boxes are sent as typed. Local (the receiver's zone): "local:DATE@TIME" is sent, where DATE and TIME are the
  // select's words when one is chosen (the server resolves them each time, so the filter keeps meaning "yesterday") and
  // the box's text otherwise.
  const REL = { from: { date: "f-from", time: "f-fromt", d: "f-fromd", s: "f-fsun", sun: "sunset", dflt: "today-1" }, to: { date: "f-to", time: "f-tot", d: "f-tod", s: "f-tsun", sun: "sunrise", dflt: "today" } };
  const EXTRA = ["tz", "fromd", "fsun", "tod", "tsun"]; // the controls beside `ids` that a saved filter must hold too
  const PRE = { slots: [], note: 0 }; // the filter presets (see below)
  const isLocal = () => $("f-tz").value === "local";
  const stamp = (k) => {
    const c = REL[k], d = $(c.date).value.trim(), t = $(c.time).value.trim();
    if (isLocal()) {
      const date = $(c.d).value || (isoOk(d) ? d : "");
      if (!date) return "";
      const tm = $(c.s).value || (tmOk(t) ? t : "");
      return "local:" + date + (tm ? "@" + tm : "");
    }
    return !isoOk(d) ? "" : tmOk(t) ? d + "T" + t : d;
  };
  function isoField(inp) {
    const wrap = document.createElement("span"); wrap.className = "isodate";
    const btn = document.createElement("button"); btn.type = "button"; btn.className = "cal"; btn.title = "Pick a date from a calendar"; btn.setAttribute("aria-label", "Pick a date");
    btn.innerHTML = '<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><path fill="none" stroke="currentColor" stroke-width="1.4" d="M2.5 3.5h11v10h-11zM2.5 6.5h11M5 2v3M11 2v3"/></svg>';
    const pick = document.createElement("input"); pick.type = "date"; pick.className = "pick"; pick.tabIndex = -1; pick.setAttribute("aria-hidden", "true");
    inp.parentNode.insertBefore(wrap, inp); wrap.append(inp, btn, pick);
    btn.onclick = () => { pick.value = isoOk(inp.value.trim()) ? inp.value.trim() : ""; try { pick.showPicker(); } catch (e) { pick.focus(); pick.click(); } };
    pick.onchange = () => { if (pick.value) { inp.value = pick.value; inp.classList.remove("bad"); inp.dispatchEvent(new Event("input", { bubbles: true })); inp.dispatchEvent(new Event("change", { bubbles: true })); } };
    inp.addEventListener("input", () => { const d = inp.value.replace(/[^\d-]/g, ""); if (d !== inp.value) inp.value = d; inp.classList.toggle("bad", inp.value !== "" && inp.value.length >= 10 && !isoOk(inp.value)); });
  }
  isoField($("n-date"));
  isoField($("f-from")); isoField($("f-to"));
  for (const id of ["f-from", "f-fromt", "f-to", "f-tot"]) {
    try { localStorage.removeItem(KEEP + id); } catch (e) { /* no storage */ } // earlier versions kept the dates across browser starts; no longer
    if (id.endsWith("t")) { // 24-hour time: impossible digits are refused as they are typed (hh 00-23, mm 00-59), the colon is added
      const el = $(id);
      el.addEventListener("input", () => {
        const raw = el.value.replace(/\D/g, "").slice(0, 4); let d = "";
        for (const ch of raw) { const n = d.length, x = +ch; if (n === 0 ? x > 2 : n === 1 ? (d[0] === "2" && x > 3) : n === 2 ? x > 5 : false) break; d += ch; }
        el.value = d.length > 2 ? d.slice(0, 2) + ":" + d.slice(2) : d;
        el.classList.remove("bad");
      });
      el.addEventListener("blur", () => { const v = el.value.trim(); if (v && !tmOk(v)) el.classList.add("bad"); });
    }
  }
  // ---- relative dates and times ----
  const W = { zone: "", abbr: "", off: 0, sun: false }; // the receiver's zone, from /api/when
  const whenGet = (v) => api("GET", "/api/when?v=" + encodeURIComponent(v));
  const spanWord = (m) => (m === 0 ? "" : (m < 0 ? "-" : "+") + (Math.abs(m) % 60 === 0 ? Math.abs(m) / 60 + "h" : Math.abs(m) + "m"));
  const spanText = (m) => (m === 0 ? "" : (m < 0 ? " \u2212 " : " + ") + Math.floor(Math.abs(m) / 60) + ":" + String(Math.abs(m) % 60).padStart(2, "0"));
  for (const k of ["from", "to"]) {
    const c = REL[k], dsel = $(c.d), ssel = $(c.s);
    dsel.append(new Option("fixed", ""));
    for (let n = 0; n <= 7; n++) dsel.append(new Option(n ? "today-" + n : "today", n ? "today-" + n : "today"));
    ssel.append(new Option("fixed", ""));
    for (let m = -180; m <= 180; m += 30) ssel.append(new Option(c.sun + spanText(m), c.sun + spanWord(m)));
  }
  const tzLabel = () => (W.abbr ? "local (" + W.abbr + ")" : "local");
  // what the boxes look like: linked ones are marked, selects are only live in local time, the sun ones need a position
  function decorate() {
    const loc = isLocal();
    for (const k of ["from", "to"]) {
      const c = REL[k];
      $(c.d).disabled = !loc; $(c.s).disabled = !loc || !W.sun;
      $(c.s).title = W.sun ? "Relative to the local " + c.sun + " at the receiving position. Fixed = the time typed in the box" : "Sunrise and sunset need the receiving position (Options, Station)";
      $(c.date).classList.toggle("rel", loc && !!$(c.d).value);
      $(c.time).classList.toggle("rel", loc && !!$(c.s).value);
    }
    $("f-tzfrom").textContent = $("f-tzto").textContent = loc ? tzLabel() : "UTC";
    $("f-tz").options[1].textContent = "Local" + (W.abbr ? " (" + W.abbr + ")" : "");
    $("f-tzinfo").textContent = loc && W.zone ? W.zone + ", UTC" + (W.off < 0 ? "\u2212" : "+") + Math.floor(Math.abs(W.off) / 60) + (Math.abs(W.off) % 60 ? ":" + String(Math.abs(W.off) % 60).padStart(2, "0") : "") : "";
  }
  async function loadZone() {
    try { const j = await api("GET", "/api/when"); W.zone = j.zone; W.abbr = j.abbr; W.off = j.offset_min; W.sun = !!j.sun; } catch (e) { /* keep what is known */ }
    decorate();
  }
  // show what a linked end means now (today and the sun move on); the server resolves the real query by itself
  async function refreshEnd(k) {
    const c = REL[k], ds = $(c.d).value, ss = $(c.s).value, dEl = $(c.date), tEl = $(c.time);
    decorate();
    if (!isLocal()) return;
    try {
      if (ds) dEl.value = (await whenGet("local:" + ds)).local_date;
      if (ss && isoOk(dEl.value)) { const j = await whenGet("local:" + dEl.value + "@" + ss); tEl.value = j.local_time; tEl.title = ""; tEl.classList.remove("bad"); }
    } catch (e) {
      if (ss) { tEl.value = ""; tEl.classList.add("bad"); tEl.title = e.message; }
    }
  }
  const refreshAll = () => Promise.all([refreshEnd("from"), refreshEnd("to")]);
  for (const k of ["from", "to"]) {
    const c = REL[k];
    $(c.d).onchange = () => refreshEnd(k);
    $(c.s).onchange = () => {
      if ($(c.s).value && !$(c.d).value && !isoOk($(c.date).value.trim())) $(c.d).value = c.dflt; // a sun time needs a day: the usual one
      $(c.time).title = ""; $(c.time).classList.remove("bad");
      refreshEnd(k);
    };
    $(c.date).addEventListener("input", () => { if ($(c.d).value) $(c.d).value = ""; decorate(); if ($(c.s).value && isoOk($(c.date).value.trim())) refreshEnd(k); }); // typing makes a date fixed again
    $(c.time).addEventListener("input", () => { if ($(c.s).value) $(c.s).value = ""; decorate(); });
  }
  // switching between UTC and local keeps the same moments: the boxes are converted, relative ones are worked out and fixed
  let tzWas = "utc";
  const kept = {}; // the relative choices set aside while the boxes show UTC, with the UTC text they were turned into
  async function switchZone() {
    const to = $("f-tz").value, from = tzWas;
    if (to === from) return;
    tzWas = to;
    for (const k of ["from", "to"]) {
      const c = REL[k], ds = $(c.d).value, ss = $(c.s).value;
      const d = ds || $(c.date).value.trim(), t = ss || $(c.time).value.trim();
      const k0 = kept[k]; delete kept[k];
      if (to === "local" && k0 && $(c.date).value.trim() === k0.date && $(c.time).value.trim() === k0.time) { // untouched while in UTC: relative again
        $(c.d).value = k0.d; $(c.s).value = k0.s;
        continue;
      }
      try {
        if (ds || isoOk(d)) {
          if (ss || tmOk(t)) { // a moment: the same one in the other zone
            const j = await whenGet(from === "local" ? "local:" + d + "@" + t : "utc:" + d + "T" + t);
            $(c.date).value = to === "local" ? j.local_date : j.utc_date;
            $(c.time).value = to === "local" ? j.local_time : j.utc_time;
          } else if (ds) {
            $(c.date).value = (await whenGet("local:" + ds)).local_date; // a day alone keeps its digits
          }
        }
      } catch (e) { /* leave the boxes as they are */ }
      if (to === "utc") {
        if (ds || ss) kept[k] = { d: ds, s: ss, date: $(c.date).value.trim(), time: $(c.time).value.trim() };
        $(c.d).value = ""; $(c.s).value = "";
      }
    }
    decorate();
    if (to === "local") refreshAll();
  }
  $("f-tz").onchange = switchZone;
  decorate();

  function params() {
    const p = new URLSearchParams();
    for (const k of ids) { let v = $("f-" + k).value.trim(); if (k === "fromt" || k === "tot") continue; if (k === "from" || k === "to") v = stamp(k); if (v) p.set(k === "freq" ? "freq" : k === "area" ? "navarea" : k === "kmin" ? "minkm" : k === "kmax" ? "maxkm" : k, v); }
    if ($("f-unid").checked) p.set("unid", "1");
    if ($("f-omit").checked) p.set("omitunid", "1");
    if ($("f-inv").checked) p.set("inv", "1");
    return $("f-on").checked ? p : new URLSearchParams(); // switched off: the settings stay in the boxes but nothing is filtered
  }
  const filterOn = () => L.q !== ""; // the filter that is applied (not what is typed in the boxes)
  const newestFirst = () => $("n-order").value === "newest";

  async function fetchRange(offset, limit) {
    const p = params();
    p.set("limit", limit); p.set("offset", offset); p.set("order", $("n-order").value);
    return api("GET", "/api/messages?" + p);
  }

  // ---- the continuous list: only the rows in view are in the table; the rest is spacer ----
  async function ensure(first, last) {
    const gen = L.gen;
    for (let c = Math.floor(Math.max(0, first) / CH); c <= Math.floor(Math.max(0, last) / CH); c++) {
      if (L.chunks.has(c) || c * CH >= L.total) continue;
      L.chunks.add(c);
      fetchRange(c * CH, CH).then((j) => {
        if (gen !== L.gen) return;
        j.records.forEach((r, k) => L.cache.set(c * CH + k, r));
        L.total = j.total; L.all = j.all;
        render();
      }).catch(() => { L.chunks.delete(c); });
    }
  }
  const idxOf = (id) => { for (const [i, r] of L.cache) if (r.id === id) return i; return -1; };
  const visRows = () => Math.max(1, Math.floor((sc.clientHeight - HDR) / ROW));

  // ---- the columns of the list: which ones, in what order and how wide is the operator's choice, kept in this browser ----
  // Every column has a cell builder; w is the default width in pixels (null: the column takes what is left, as the station does).
  // The rows keep their height whatever is shown: nothing wraps, long values are cut with an ellipsis.
  const COLS = [
    { id: "utc", label: "UTC received", w: 172, tip: "When the message began (UTC)", cell: (r) => el("td", { text: NX.stamp(r.rx), "data-f": "utc" }) },
    { id: "ch", label: "Freq", w: 84, tip: "Frequency in kHz (with the receiving channel when there are two)", cell: (r) => el("td", { text: r.ch }, NX.secondOn() ? el("span", { class: "chb", text: String((r.rcv || 0) + 1), title: "Received on channel " + ((r.rcv || 0) + 1) }) : null) },
    { id: "q", label: "Q", w: 42, tip: "Signal quality", cell: (r) => el("td", { text: r.q.toFixed(0) }) },
    { id: "b1", label: "B1", w: 42, tip: "Station (ID) letter", cell: (r) => el("td", { text: r.b1 || "?", class: r.man ? "man" : "" }) },
    { id: "b2", label: "B2", w: 42, tip: "Subject letter", cell: (r) => el("td", { text: r.b2 }) },
    { id: "ser", label: "Msg#", w: 58, tip: "Message number", cell: (r) => el("td", { text: r.ser || "?" }) },
    { id: "area", label: "Area", w: 54, tip: "NAVAREA", cell: (r) => el("td", { text: String(r.area), class: r.man ? "man" : "" }) },
    { id: "st", label: "Station", w: null, min: 150, tip: "The station the message was identified as (the operator's comment in brackets)", cell: (r) => el("td", { text: r.st + (r.cmt ? ` [${r.cmt}]` : ""), title: r.st + (r.cmt ? ` [${r.cmt}]` : "") }) },
    { id: "km", label: "Dist km", w: 74, loc: true, tip: "Distance from your receiver to the station", cell: (r) => el("td", { class: "km", text: r.km ? r.km.toFixed(0) : "" }) },
    { id: "brg", label: "Bearing", w: 72, loc: true, off: true, tip: "Bearing from your receiver to the station, in degrees", cell: (r) => el("td", { class: "km", text: r.km ? String(Math.round(r.brg || 0)) + "\u00b0" : "" }) },
    { id: "sc", label: "Score", w: 60, off: true, tip: "Points of the identification (see Why? in the Review)", cell: (r) => el("td", { text: r.sc ? r.sc.toFixed(1) : "" }) },
    { id: "kind", label: "Kind", w: 92, tip: "message, incomplete or fragment", cell: (r) => el("td", { text: r.kind }) },
    { id: "inv", label: "Pol", w: 46, tip: "inv: decoded in inverted polarity (mark and space the other way round), all or part of the message", cell: (r) => el("td", { class: "inv", text: r.inv ? "inv" : "", title: r.inv ? `${r.inv} of ${r.lines} lines decoded in inverted polarity` : "" }) },
  ];
  // the columns: moved, resized and chosen by the operator (grid.js); distance and bearing need the receiver's position
  const G = NX.grid({ key: "nx-logcols", table: $("log-table"), head: $("log-head"), colgroup: $("log-cols"), cols: COLS, ok: (c) => !c.loc || !!NX.state.loc, change: () => render() });
  function render() {
    if (G.stale()) G.build();
    $("f-km-wrap").hidden = !NX.state.loc;
    $("p-rcv").hidden = !NX.secondOn();
    pickBoxes("rcv").forEach((x, i) => { x.parentNode.hidden = i >= (NX.channels || 4); });
    indicate();
    const first = Math.max(0, Math.floor(sc.scrollTop / ROW)), vis = visRows() + 2;
    const start = Math.max(0, first - 3), end = Math.min(L.total, first + vis + 3);
    const n = L.sel.size;
    $("n-selinfo").textContent = n > 1 ? `${n} records selected` : "";
    $("n-open").disabled = !L.selId;
    if (rvActive()) updateNav();
    $("n-report").disabled = n < 1;
    $("n-report").title = (n > 1 ? `Add the ${n} selected records to your report (kept in this browser)` : "Add the selected record to your report (kept in this browser)") + "\nAlt-click a row in the list to add just that record";
    $("n-delete").disabled = !admin() || n < 1;
    $("n-delete").title = (n > 1 ? `Delete the ${n} selected records.\nThey are saved first: the undo button brings them back.` : "Delete the selected record.\nIt is saved first: the undo button brings it back.") + "\nKey: Delete";
    const tb = document.querySelector("#log-table tbody");
    const rows = [];
    const cs = G.cols();
    const spacer = (h) => { const tr = el("tr", { class: "spacer" }); tr.style.height = h + "px"; tr.append(el("td", { colspan: String(cs.length) })); return tr; };
    if (start > 0) rows.push(spacer(start * ROW));
    for (let i = start; i < end; i++) {
      const r = L.cache.get(i);
      if (!r) { const tr = el("tr", { class: "ph" }); tr.append(el("td", { colspan: String(cs.length), text: "\u2026" })); rows.push(tr); continue; }
      const tr = el("tr", { "data-id": r.id, "data-i": i, class: (L.sel.has(r.id) ? "sel " : "") + (r.id === L.selId ? "cur " : "") + (r.st === "UNID" ? "unid" : "") });
      tr.append(...cs.map((c) => c.cell(r)));
      rows.push(tr);
    }
    if (end < L.total) rows.push(spacer((L.total - end) * ROW));
    const top = sc.scrollTop;
    tb.replaceChildren(...rows);
    if (sc.scrollTop !== top) sc.scrollTop = top; // the browser may clamp it while the rows are replaced
    ensure(start, end - 1);
  }
  NX.listen("channels", () => { if (L.loaded) render(); });
  sc.addEventListener("scroll", () => { if (sc.clientHeight > 0) L.top = sc.scrollTop; }, { passive: true }); // the place to come back to: a tab that is hidden or moved loses its scroll position
  sc.addEventListener("scroll", () => { if (!L.gotoAt || performance.now() - L.gotoAt > 600) $("n-date").value = ""; requestAnimationFrame(render); }); // scrolling by hand forgets the "go to date"
  window.addEventListener("resize", () => { if (L.loaded) render(); });

  function scrollToIndex(i) {
    const top = i * ROW, bottom = top + ROW;
    if (top < sc.scrollTop) sc.scrollTop = top;
    else if (bottom > sc.scrollTop + sc.clientHeight - HDR) sc.scrollTop = bottom - sc.clientHeight + HDR;
    render();
  }
  // the list must already be as tall as the whole log, or the browser clamps the scroll position (first time the tab is
  // opened, the table is still empty): so a spacer of full height goes in first
  const toEnd = (latest) => {
    if (latest === "bottom") {
      const tr = el("tr", { class: "spacer" }); tr.style.height = L.total * ROW + "px"; tr.append(el("td", { colspan: String(G.cols().length) }));
      document.querySelector("#log-table tbody").replaceChildren(tr);
    }
    sc.scrollTop = latest === "bottom" ? L.total * ROW + HDR : 0; render();
  };
  const jumpLatest = () => toEnd(newestFirst() ? "top" : "bottom");

  // a fresh query (filters or order changed): forget everything and show the latest records
  async function reload() {
    L.scope = null;
    L.gen++; L.cache.clear(); L.chunks.clear();
    const q = params().toString();
    try { const j = await fetchRange(0, 1); L.total = j.total; L.all = j.all; } catch (e) { $("n-selinfo").textContent = "error: " + e.message; return; }
    L.q = q; L.lt = L.total; L.la = L.all; L.hid0 = L.all - L.total; // what the filter hid when it was applied
    L.sel = new Set(); L.selId = 0; L.anchor = -1;
    jumpLatest();
    select(0);
  }
  // new or changed records arrived: the view, the selection and an open edit stay exactly where they are. Rows are kept by
  // position in the list; when the newest records come first, new ones push everything down by the change in the total,
  // so cached rows, the edit cell, the anchor and the scroll position are shifted by that amount (scrolled to the top or to
  // the end of the list the view follows the new rows instead). The cache is only marked stale and refilled in place.
  // One exception to the frozen view: when the Review (tab or pop-up) shows the newest record of the list and a newer one
  // arrives, the selection moves on to it, so that the Review keeps showing the latest message. Not while several records
  // are being read in turn, nor while the Review is in use (text selected, the reverse box or a field being edited).
  // The refresh also runs while the Review tab hides the Log tab (the same tile), with the table's place kept in L.top.
  async function refresh() {
    // with anything selected or being edited the view is frozen: it never follows the new rows, at the top or at the end
    const frozen = L.sel.size > 0 || L.selId > 0, hidden = sc.clientHeight === 0;
    const atEnd = !hidden && !frozen && !newestFirst() && sc.scrollTop + sc.clientHeight >= sc.scrollHeight - 4, atTop = !hidden && !frozen && newestFirst() && sc.scrollTop < 4;
    const old = L.total, ord = $("n-order").value, qs = params().toString();
    const newest0 = newestFirst() ? 0 : old - 1, held = L.cache.get(newest0);
    const follow = rvActive() && !L.scope && L.sel.size <= 1 && L.selId > 0 && !L.gone && L.rec && L.rec.id === L.selId && (held ? held.id === L.selId : pos() === newest0);
    let j;
    try { j = await fetchRange(0, 1); } catch (e) { return; }
    if (ord !== $("n-order").value || qs !== params().toString()) return; // the query changed meanwhile: reload() handles it
    L.total = j.total; L.all = j.all; L.lt = j.total; L.la = j.all;
    const d = newestFirst() ? L.total - old : 0;
    L.gen++; L.chunks.clear();
    if (d) {
      const moved = new Map();
      for (const [i, r] of L.cache) if (i + d >= 0) moved.set(i + d, r);
      L.cache = moved;
      if (L.anchor >= 0) L.anchor += d;
      if (hidden) { if (frozen || L.top >= 4) L.top += d * ROW; } // (the place to come back to)
      else if (!atTop) sc.scrollTop += d * ROW;
    }
    if (atEnd) sc.scrollTop = L.total * ROW + HDR;
    render();
    if (follow && L.total > old && !reviewBusy()) {
      const i = newestFirst() ? 0 : L.total - 1;
      if (hidden) L.top = newestFirst() ? 0 : L.total * ROW + HDR; // (shown later at the new record)
      await selectIndex(i);
      return;
    }
    if (L.selId && rvActive()) reloadRecord(L.selId);
  }
  // the Review is in use: text selected in the message, the reverse box holding text, or a field of it being edited
  function reviewBusy() {
    const a = document.activeElement, sel = window.getSelection();
    if (a && rvBody.contains(a) && /INPUT|SELECT|TEXTAREA/.test(a.tagName)) return true;
    if (revSrc || $("rev-out").value.trim()) return true;
    return !!(sel && !sel.isCollapsed && sel.anchorNode && $("rec-text").contains(sel.anchorNode));
  }
  // re-read the current record; the text pane is rebuilt only when it really changed
  // (New records elsewhere change a record's identification evidence, `why`, a little. Only what changed is redrawn: the
  // message text keeps a selection in it unless its own content changed (textKey), and while a field of the record info
  // is being edited the redraw waits until the field is left, so that what is typed there is not lost.)
  async function reloadRecord(id) {
    if (editingInfo()) { L.reloadLater = id; return; }
    let rec;
    try { rec = await api("GET", "/api/messages/" + id); } catch (e) { return; }
    if (L.selId !== id) return;
    if (L.rec && L.rec.id === id && JSON.stringify(L.rec) === JSON.stringify(rec)) return;
    if (editingInfo()) { L.reloadLater = id; return; }
    L.rec = rec; showRecord();
  }
  function editingInfo() {
    const a = document.activeElement;
    return !!(a && /INPUT|SELECT|TEXTAREA/.test(a.tagName) && ($("rec-info").contains(a) || $("rec-ident").contains(a)));
  }

  // ---- go to a date: binary search on the (time ordered) list ----
  async function atIndex(i) {
    if (L.cache.has(i)) return L.cache.get(i);
    const j = await fetchRange(i, 1);
    return j.records[0];
  }
  async function gotoDate() {
    const v = $("n-date").value.trim();
    if (!isoOk(v) || !L.total) return;
    const t0 = Date.parse(v + "T00:00:00Z"), t1 = t0 + 86400000;
    let lo = 0, hi = L.total;
    try {
      while (lo < hi) {
        const mid = (lo + hi) >> 1, r = await atIndex(mid);
        const hit = newestFirst() ? r.rx < t1 : r.rx >= t0;
        if (hit) hi = mid; else lo = mid + 1;
      }
    } catch (e) { return; }
    const i = Math.min(lo, L.total - 1);
    L.gotoAt = performance.now(); // the scroll that follows is ours: it must not clear the date
    sc.scrollTop = i * ROW;
    render();
    selectIndex(i);
    if (document.activeElement && document.activeElement !== sc) document.activeElement.blur();
    sc.focus({ preventScroll: true }); // the arrow keys now move through the records
  }

  // ---- the message pane under the list: the current record's text, and the splitter that sets its height (kept in this browser) ----
  const PH = "nx-log-pane";
  const pane = { h: 170, shown: true };
  try { const v = JSON.parse(localStorage.getItem(PH) || "null"); if (v && v.h >= 60) pane.h = v.h; if (v && v.shown === false) pane.shown = false; } catch (e) { /* default */ }
  const paneMax = () => Math.max(80, $("tab-log").clientHeight - 200);
  function applyPane() {
    const pn = $("logpane"), shown = pane.shown;
    pane.h = Math.max(60, Math.min(paneMax(), pane.h));
    pn.hidden = !shown;
    pn.style.setProperty("--lp-h", pane.h + "px");
    $("logsplit").setAttribute("aria-valuenow", shown ? String(Math.round(pane.h)) : "0");
    try { localStorage.setItem(PH, JSON.stringify({ h: Math.round(pane.h), shown })); } catch (e) { /* private mode */ }
    if (L.loaded) requestAnimationFrame(render); // the list changed height: its rows are placed again
  }
  // the status line under the message: the stations on air when the message began (the one it was named for in bold)
  function paintStat() {
    const bars = [$("lp-stat"), $("ld-stat")], r = L.rec;
    if (!r || r.id !== L.selId || !r.rx) { bars.forEach((b) => b.replaceChildren()); return; }
    if (!NX.stationList().length) { NX.loadStations().then(() => { if (L.rec === r) paintStat(); }).catch(() => {}); return; }
    const f = Number(r.ch) > 100000 ? Number(r.ch) / 1000 : Number(r.ch), a = NX.onAirAt(f, new Date(r.rx), r.sid);
    const parts = () => {
      const p = [`ON AIR ${f}kHz ${a.hhmm}UTC  `];
      if (!a.on.length) p.push("no station");
      a.on.forEach((s, i) => { if (i) p.push("   "); p.push(s.own ? el("b", { text: s.text }) : s.text); });
      if (a.notDue) p.push(`   \u2014   named station ${a.notDue} is not scheduled at this time`);
      return p;
    };
    bars.forEach((b) => b.replaceChildren(...parts()));
  }
  function paintPane() {
    const r = L.rec, tx = $("lp-text"), inf = $("lp-info");
    if (!r || r.id !== L.selId) { tx.replaceChildren(); $("lp-stat").replaceChildren(); $("ld-stat").replaceChildren(); inf.textContent = L.sel.size > 1 ? `${L.sel.size} records selected` : "No record selected"; return; }
    paintStat();
    inf.textContent = [NX.hex(r.id), NX.stamp(r.rx) + " UTC", r.ch ? r.ch + " kHz" : "", r.st || "", r.kind].filter(Boolean).join("  \u00b7  ");
    NX.fillRecordText(tx, r, { cor: true });
    tx.scrollTop = 0;
  }
  {
    const sp = $("logsplit");
    let y0 = 0, h0 = 0;
    sp.addEventListener("pointerdown", (e) => { sp.setPointerCapture(e.pointerId); sp.classList.add("drag"); y0 = e.clientY; h0 = pane.shown ? pane.h : 0; e.preventDefault(); });
    sp.addEventListener("pointermove", (e) => {
      if (!sp.classList.contains("drag")) return;
      const h = h0 + (y0 - e.clientY); // dragging up makes the pane taller
      if (h < 40) { if (pane.shown) { pane.shown = false; applyPane(); } return; }
      pane.shown = true; pane.h = h; applyPane();
    });
    const up = () => sp.classList.remove("drag");
    sp.addEventListener("pointerup", up); sp.addEventListener("pointercancel", up);
    sp.addEventListener("dblclick", () => { pane.shown = !pane.shown; applyPane(); });
    sp.addEventListener("keydown", (e) => {
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      e.preventDefault();
      pane.shown = true; pane.h += e.key === "ArrowUp" ? 20 : -20; applyPane();
    });
    window.addEventListener("resize", applyPane);
    NX.paneRefit = applyPane;
  }

  // ---- selection and record text ----
  // show one record (the "current" one) in the text pane; `keep` leaves the selection set alone
  async function select(id, keep) {
    L.selId = id; if (!keep) L.gone = false;
    if (id) { L.end = false; $("rec-text").classList.remove("endlist"); }
    if (!keep) L.sel = id ? new Set([id]) : new Set();
    render();
    if (!id) { paintPane(); $("rec-text").textContent = ""; L.textKey = null; $("rev-sug").hidden = true; $("rec-info").replaceChildren(); $("rec-ident").replaceChildren(); $("rec-title").textContent = ""; L.rec = null; return; }
    let rec;
    try { rec = await api("GET", "/api/messages/" + id); } catch (e) { $("rec-text").textContent = e.message; L.textKey = null; return; }
    if (L.selId !== id) return; // the user has moved on
    L.rec = rec;
    paintPane();
    revClear();
    showRecord();
  }
  async function selectIndex(i) {
    L.scope = null; // (the table moves on: no longer reading the selection)
    i = Math.max(0, Math.min(L.total - 1, i));
    if (i < 0) return;
    L.anchor = i;
    scrollToIndex(i);
    const r = (!L.gone && L.cache.get(i)) || (await fetchRange(i, 1)).records[0]; // (after an edit the cached rows can be out of date)
    if (r) { L.cache.set(i, r); select(r.id); }
  }

  // The record's lines for display: the effective text (raw with the operator's <revisions>), with the autocorrected words
  // in [brackets] (hover: what was received). Revised stretches get their own background (hover: what was received).
  // Every line is a span.ln with the quality prefix in span.pfx and the text in span.tx, so a selection can be traced
  // back to a line.
  const enc = new TextEncoder(), dec = new TextDecoder();
  // The suggestions of the server that are not revised yet (a stretch that overlaps a revision is left out), per line: {s, e, t}
  const pendingCands = (r) => (r.rv || []).map((list, i) => (list || []).filter((c) => !(r.rev || []).some((v) => v.l === i && c.s < v.e && v.s < c.e)));
  // A line with stretches that look decoded in the wrong shift, or shown reversed as a whole (rl = the reversed line): built from the
  // received text, so that a selection still gives the received text. What is shown instead of a word is drawn over it (span.vis,
  // data-v): the characters are the same in number, and the font has a fixed width.
  function segmentLine(tx, raw, revs, cands, rl) {
    const bytes = enc.encode(raw), sub = (a, b) => dec.decode(bytes.subarray(a, b));
    const rune = (bytePos) => Array.from(sub(0, bytePos)).length;
    const rch = rl ? Array.from(rl) : null;
    const words = (into, received, shown) => {
      const rp = received.split(/(\s+)/), vp = shown === null ? null : shown.split(/(\s+)/);
      rp.forEach((tok, k) => {
        if (tok === "") return;
        if (/^\s+$/.test(tok) || !vp || vp[k] === undefined || vp[k] === tok) { into.append(tok); return; }
        const sp = el("span", { class: "vis" });
        sp.dataset.v = vp[k];
        sp.append(tok);
        into.append(sp);
      });
    };
    const gap = (a, b) => { if (b > a) words(tx, sub(a, b), rch ? rch.slice(rune(a), rune(b)).join("") : null); };
    const items = [...revs.map((v) => ({ s: v.s, e: v.e, rev: v })), ...cands.map((c) => ({ s: c.s, e: c.e, cand: c }))].sort((x, y) => x.s - y.s);
    let at = 0;
    for (const it of items) {
      if (it.s < at) continue;
      gap(at, it.s);
      if (it.rev) tx.append(el("span", { class: "revd", title: "replaced by the operator; received: " + it.rev.o, text: "<" + it.rev.n + ">" }));
      else {
        const rec = sub(it.s, it.e);
        const sp = el("span", { class: "cand", "data-s": String(it.s), "data-e": String(it.e), "data-t": it.cand.t,
          title: "Looks as if it was decoded in the wrong shift. Received: " + rec + (admin() ? "\nClick to put the reversed text into the message (undo is possible)." : "\nLog in as administrator to change the message.") });
        words(sp, rec, it.cand.t);
        tx.append(sp);
      }
      at = it.e;
    }
    gap(at, bytes.length);
  }

  NX.fillRecordText = (pre, r, opt) => {
    const cor = opt.cor && r.cor ? r.cor.split("\n") : null;
    pre.replaceChildren();
    pre.classList.toggle("showrev", !!opt.rl);
    r.lines.forEach((l, i) => {
      if (i) pre.append("\n");
      const base = r.eff ? r.eff[i] : l.x;
      const c = cor && cor[i] !== undefined ? cor[i] : base;
      const revs = (r.rev || []).filter((v) => v.l === i).sort((a, b) => a.s - b.s);
      const ln = el("span", { class: "ln" + (l.inv ? " inv" : ""), "data-i": i }), tx = el("span", { class: "tx" });
      ln.append(el("span", { class: "pfx", text: NX.lineText({ t: Date.parse(l.t), q: l.q, x: "" }), title: l.inv ? "Decoded in inverted polarity (mark and space the other way round)" : null }), tx);
      const cands = (opt.cands && opt.cands[i]) || [];
      if (cands.length || opt.rl) {
        segmentLine(tx, l.x, revs, cands, opt.rl ? opt.rl[i] : null);
        for (const sp of tx.querySelectorAll(".cand")) sp.dataset.l = String(i);
        pre.append(ln);
        return;
      }
      const baseTok = base.split(/(\s+)/);
      let into = tx, rv = 0, open = null;
      c.split(/(\s+)/).forEach((tok, k) => {
        let node = tok;
        if (c !== base && tok.includes("[") && baseTok[k] !== undefined) node = el("span", { class: "fix", title: "received: " + baseTok[k], text: tok });
        if (!open && tok.includes("<") && revs[rv]) { open = el("span", { class: "revd", title: "replaced by the operator; received: " + revs[rv].o }); tx.append(open); into = open; }
        into.append(node);
        if (open && tok.includes(">")) { open = null; into = tx; rv++; }
      });
      pre.append(ln);
    });
  };

  // the whole record's lines through the shift reverser (for "show shift-reversed"), kept for the record
  let rvKey = "", rvLines = null;
  async function reversedLines(r) {
    const key = r.id + ":" + r.v;
    if (rvKey !== key) {
      const t = (await api("POST", "/api/reverse", { text: r.lines.map((l) => l.x).join("\n") })).text.split("\n");
      rvKey = key; rvLines = t;
    }
    return rvLines;
  }
  // the keywords the identification found, marked in the text (the text itself is not changed)
  function markWords(pre, words) {
    const ws = [...new Set((words || []).map((w) => w.toUpperCase()).filter(Boolean))].sort((a, b) => b.length - a.length);
    if (!ws.length) return;
    const esc = (x) => x.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    const re = new RegExp(ws.map(esc).join("|"), "gi");
    pre.normalize(); // (the text is built word by word: join the pieces so that a keyword of several words can match)
    const walker = document.createTreeWalker(pre, NodeFilter.SHOW_TEXT, { acceptNode: (n) => (n.parentElement.closest(".pfx, .vis, .cand, .revd, .fix") ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT) });
    const nodes = [];
    while (walker.nextNode()) nodes.push(walker.currentNode);
    for (const n of nodes) {
      const t = n.data;
      re.lastIndex = 0;
      if (!re.test(t)) continue;
      re.lastIndex = 0;
      const frag = document.createDocumentFragment();
      let at = 0, mm;
      while ((mm = re.exec(t))) {
        frag.append(t.slice(at, mm.index), el("mark", { class: "kwhit", text: mm[0], title: NX.glossOf(mm[0]) || null }));
        at = mm.index + mm[0].length;
      }
      frag.append(t.slice(at));
      n.replaceWith(frag);
    }
  }
  // ZCZC, NNNN and their figures-shift readings, also damaged (NX.findMarkers, markers.js): hits are marked in the text
  // (the text itself is not changed). A stretch that is drawn as something else (a reversal candidate, a repaired word, a revision)
  // is left alone.
  function markMarkers(pre) {
    pre.normalize();
    const walker = document.createTreeWalker(pre, NodeFilter.SHOW_TEXT, { acceptNode: (n) => (n.parentElement.closest(".pfx, .vis, .cand, .revd, .fix, .zhit") ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT) });
    const nodes = [];
    while (walker.nextNode()) nodes.push(walker.currentNode);
    let n = 0;
    for (const node of nodes) {
      const t = node.data, hits = NX.findMarkers(t);
      if (!hits.length) continue;
      const frag = document.createDocumentFragment();
      let at = 0;
      for (const h of hits) {
        frag.append(t.slice(at, h.s), el("mark", { class: "zhit", text: t.slice(h.s, h.e),
          title: h.note + (t.slice(h.s, h.e) === h.p ? "" : "\nreceived: " + t.slice(h.s, h.e)) }));
        at = h.e;
        n++;
      }
      frag.append(t.slice(at));
      node.replaceWith(frag);
    }
    return n;
  }
  // what the text pane shows depends on: the record without its identification evidence (except the keywords marked while
  // the evidence is open), the display check boxes and the role
  function textKey(r) {
    const o = Object.assign({}, r, { why: whyIsOpen(r) && r.why ? r.why.words : null });
    return JSON.stringify([o, $("rec-cand").checked, $("rec-showrev").checked, $("rec-zap").checked, $("rec-cor").checked, admin()]);
  }
  function showText() {
    const r = L.rec, key = textKey(r);
    L.textKey = key;
    const cands = $("rec-cand").checked ? pendingCands(r) : [], n = cands.reduce((a, l) => a + l.length, 0);
    const paint = (rl) => { if (L.textKey === key) { NX.fillRecordText($("rec-text"), r, { cor: $("rec-cor").checked, cands, rl }); if (whyIsOpen(r) && r.why) markWords($("rec-text"), r.why.words); if ($("rec-zap").checked) markMarkers($("rec-text")); } };
    if ($("rec-showrev").checked) reversedLines(r).then(paint, () => paint(null)); else paint(null);
    // stretches that look as if they were decoded in the wrong shift are marked in the text; one click accepts one, or all
    const box = $("rev-sug");
    box.replaceChildren();
    box.hidden = !n;
    if (n) {
      box.append(`${n} stretch${n > 1 ? "es look" : " looks"} as if decoded in the wrong shift: marked in the text, click one to put the reversed text in. `);
      const b = el("button", { type: "button", class: "linkbtn", disabled: !admin(), text: `Accept all (${n})`, title: "Put the reversed text of all of them into the message (one step: undo puts them back)" });
      b.onclick = () => {
        const ops = [];
        cands.forEach((list, i) => list.forEach((c) => ops.push({ op: "add", l: i, s: c.s, e: c.e, t: c.t })));
        patch(ops.length === 1 ? { rev: ops[0] } : { revs: ops.slice(0, 200) });
      };
      box.append(b);
    }
    // the operator's revisions, with a way back
    const rl = $("rev-list");
    rl.replaceChildren();
    rl.hidden = !(r.rev && r.rev.length);
    if (!rl.hidden) {
      rl.append("Revised by the operator: ");
      r.rev.forEach((v, n) => {
        const b = el("button", { type: "button", class: "linkbtn", disabled: !admin(), title: "Put the received text back", text: `<${v.n}> (received ${v.o})  \u21b6 undo` });
        b.onclick = () => patch({ rev: { op: "del", i: n } });
        rl.append(b, " ");
      });
      if (r.rev.length > 1) { const b = el("button", { type: "button", class: "linkbtn", disabled: !admin(), text: "undo all" }); b.onclick = () => patch({ rev: { op: "clear" } }); rl.append(b); }
    }
  }
  $("rec-showrev").onchange = () => { syncDelete(); if (L.rec) showText(); };
  $("rec-cand").onchange = () => { try { localStorage.setItem("nx-cand", $("rec-cand").checked ? "1" : "0"); } catch {} if (L.rec) showText(); };
  $("rec-zap").onchange = () => { try { localStorage.setItem("nx-zap", $("rec-zap").checked ? "1" : "0"); } catch {} if (L.rec) showText(); };
  $("rec-zap").checked = (() => { try { return localStorage.getItem("nx-zap") === "1"; } catch { return false; } })();
  $("rec-cand").checked = (() => { try { return localStorage.getItem("nx-cand") === "1"; } catch { return false; } })();
  // a click on a marked stretch accepts it (not when text is being selected)
  $("rec-text").addEventListener("click", (e) => {
    const c = e.target.closest(".cand");
    if (!c || !admin() || String(window.getSelection())) return;
    patch({ rev: { op: "add", l: Number(c.dataset.l), s: Number(c.dataset.s), e: Number(c.dataset.e), t: c.dataset.t } });
  });
  $("rec-cor").checked = (() => { try { return localStorage.getItem("nx-cor") !== "0"; } catch { return true; } })();
  $("rec-cor").onchange = () => { try { localStorage.setItem("nx-cor", $("rec-cor").checked ? "1" : "0"); } catch {} if (L.rec) showText(); };

  function showRecord() {
    const r = L.rec;
    paintPane();
    updateNav();
    if (textKey(r) !== L.textKey) showText(); // (unchanged: left alone, with any selection in it)
    // fixed grid, three rows of three label/value pairs; values never wrap, so nothing moves
    const val = (t, tip) => el("span", { class: "v", text: t, title: tip || t });
    // B1 and NAVAREA can be set by the operator here (and only here)
    const fieldIn = (f, val, len, ok, title) => {
      const inp = el("input", { type: "text", class: "mini", maxlength: String(len), value: val, disabled: !admin(), title });
      inp.onkeydown = (e) => { if (e.key === "Enter") inp.blur(); e.stopPropagation(); };
      inp.onchange = () => {
        const v = inp.value.trim();
        if (!ok(v)) { inp.classList.add("bad"); return; }
        if (v === val.trim()) return;
        patch({ [f]: f === "b1" ? v.toUpperCase() : Number(v) });
      };
      return inp;
    };
    const b1na = el("span", { class: "nowrap" }, fieldIn("b1", r.b1 || "", 1, (v) => /^[A-Za-z?]$/.test(v), "Station ID letter (B1) set by the operator"), " / ", fieldIn("area", String(r.area || ""), 2, (v) => /^\d{1,2}$/.test(v), "NAVAREA number set by the operator"));
    const setBy = (r.im ? `${r.im} (score ${r.is.toFixed(1)})` : r.man ? "operator" : "not set") + (r.im && r.man ? "; B1 / NAVAREA set by operator" : "");
    const cm = el("input", { type: "text", value: r.cmt || "", maxlength: "120", disabled: !admin(), placeholder: "comment" });
    cm.onchange = () => patch({ cmt: cm.value });
    cm.onkeydown = (e) => { if (e.key === "Enter") cm.blur(); e.stopPropagation(); };
    const notes = [r.sfix ? `Start: ${r.sfix} read as ZCZC (recognized by its position and what follows)` : "", r.rev && r.rev.length ? `${r.rev.length} stretch${r.rev.length > 1 ? "es" : ""} replaced by the operator (shown in <angle brackets>)` : ""].filter(Boolean).join("\n");
    const dl = el("dl", { class: "dlginfo" });
    const add = (k, v) => dl.append(el("dt", { text: k }), el("dd", {}, v));
    // a record opened without a station starts with the evidence open (and keeps it open when the station is set from there)
    if (r.st === "UNID" && whyRec.id !== r.id) whyRec = { id: r.id, open: true, auto: true };
    const slotTxt = el("span", { class: "slotl", title: "Time slot (station letter) the message started in" });
    NX.loadStations().then((byId) => { if (L.rec === r) slotTxt.textContent = " [" + (slotLetters(r, byId).join("/") || "none") + "]"; }).catch(() => {});
    const whyBtn = r.why ? el("button", { type: "button", class: "whybtn", title: "How the station was worked out: every station that was scored and what its points came from" }) : null;
    if (whyBtn) {
      const label = () => { whyBtn.textContent = (whyIsOpen(r) ? "\u25be" : "\u25b8") + " Why?"; whyBtn.setAttribute("aria-expanded", String(whyIsOpen(r))); };
      label();
      whyBtn.onclick = () => {
        const open = !whyIsOpen(r);
        if (!(whyRec.id === r.id && whyRec.auto)) whyOpen = open; // (the choice for records that have a station is remembered)
        whyRec = { id: r.id, open, auto: whyRec.id === r.id && whyRec.auto };
        label(); identBlock(L.rec).catch(() => {}); showText();
      };
    }
    add("Msg Start", el("span", { class: "v", title: NX.stamp(Date.parse(r.rx)) + " UTC" }, NX.stamp(Date.parse(r.rx)) + " UTC", slotTxt)); add("B1 / NAVAREA", b1na);
    add("Set by", el("span", { class: "setby" }, val(setBy), whyBtn || ""));
    const nInv = r.lines.filter((l) => l.inv).length;
    add("Frequency", nInv ? el("span", { class: "v" }, r.ch + " kHz ", el("span", { class: "invb", text: "inverted", title: `${nInv} of ${r.lines.length} lines decoded in inverted polarity (mark and space the other way round). Their time stamps are coloured in the text.` })) : val(r.ch + " kHz")); add("Msg Header", val((r.b1 || "?") + (r.b2 || "?") + (r.ser || "??"), notes || undefined)); add("Comment", cm);
    add("Station", val(r.st)); add("Msg ID#", val(NX.hex(r.id), `Quality ${r.q.toFixed(1)}`)); add("Override:", el("span", { class: "ovr", id: "rec-ovr" }));
    const box = $("rec-info");
    box.replaceChildren(dl);
    identBlock(r).catch(() => {});
  }

  // Station identification under the message data, in a block of its own (so that it keeps its place when a record is edited):
  //  - the evidence, opened by the "Why?" button next to "Set by" (a record without a station starts with it open): a grid with
  //    every station that was scored, best first, with a Use button for each and the parts of its score, and the rules;
  //  - the choice of any station of the frequency.
  // Using a station works for any record: the result is a "forced ID" when the message text does not support it. Distances are
  // used only to choose, never shown.
  let whyOpen = false;               // the operator's choice for records that have a station
  let whyRec = { id: 0, open: false }; // the choice for the record that is open (a record without a station starts open)
  const whyIsOpen = (r) => (whyRec.id === r.id ? whyRec.open : whyOpen);
  // the time slots (station letters) of the frequency that the message started in
  function slotLetters(r, byId) {
    const d = new Date(r.rx), m = d.getUTCHours() * 60 + d.getUTCMinutes();
    const mins = (t) => { const [h, mm] = String(t).split(":").map(Number); return h * 60 + mm; };
    const on = (s) => s.times.some((t) => t && !isNaN(mins(t)) && ((m - mins(t)) % 1440 + 1440) % 1440 < 10);
    return [...new Set([...byId.values()].filter((s) => !s.deleted && s.freq === r.ch && on(s)).map((s) => s.b1))].sort();
  }
  // The candidates as a grid, best first: station, Use, total, and the parts of the score as badges (UID, GID, SLOT, DIST, HIST).
  // Numbers are padded with blanks, not zeros, so that the columns line up.
  const num = (v, d, w) => v.toFixed(d).padStart(w, " ");
  const sum = (c, k) => c.terms.reduce((a, t) => a + (t.k === k ? t.p : 0), 0);
  const words = (c, k, en) => [...new Set(c.terms.filter((t) => t.k === k && t.p >= 0 && t.kw).map((t) => t.kw))].map((w) => (en && NX.glossOf(w) ? `${w} (${NX.glossOf(w)})` : w)).join(", ") || "none found";
  function whyPanel(w, byId) {
    const p = el("div", { class: "whyp" });
    if (!w.cands.length || w.kept) p.append(el("div", { class: "small whynote", text: w.reason || "No station was scored." }));
    const g = el("div", { class: "whyg" });
    const useTip = "Identify the record as this station (sets B1 and NAVAREA to its own). The identification is marked \"forced ID\" when the message text does not support it.";
    const badge = (text, tip, strike) => el("span", { class: "bdg" + (strike ? " strike" : ""), title: tip, text });
    const d = new Date(L.rec.rx), m = d.getUTCHours() * 60 + d.getUTCMinutes();
    let shown = w.cands.slice().sort((x, y) => y.score - x.score).slice(0, 3);
    const cho = w.cands.find((c) => c.chosen);
    if (cho && !shown.includes(cho)) shown[2] = cho; // (the station of the record is always among the rows)
    for (const c of shown) {
      const st = byId.get(c.id);
      const slotPts = sum(c, "slot");
      const inSlot = slotPts > 0 && st && st.times.some((t) => { const [h, mm] = String(t).split(":").map(Number); const dd = ((m - (h * 60 + mm)) % 1440 + 1440) % 1440; return t && (dd <= 30 || dd >= 1439); });
      const b = el("button", { text: "Use", disabled: !admin() || c.chosen, title: c.chosen ? "This is the station of the message" : useTip });
      b.onclick = () => useCandidate(c.id);
      g.append(
        el("span", { class: "whyn" + (c.chosen ? " chosen" : ""), title: c.label, text: c.label }),
        el("span", { class: "whys", title: "This station's time slot", text: st ? st.b1 : "" }),
        b,
        el("span", { class: "whytot", text: "Total=" + num(c.score, 2, 5) }),
        badge("UID=" + num(sum(c, "uid"), 1, 4), "unique: " + words(c, "uid", true)),
        badge("GID=" + num(sum(c, "gid"), 2, 4), "geographic: " + words(c, "gid", true)),
        badge("SLOT=" + num(slotPts, 1, 3), w.b1_known ? "B1 read; ignored" : inSlot ? "message started in slot " + (st ? st.b1 : "") : "message did not start in a slot of this station", w.b1_known),
        badge("DIST=" + num(sum(c, "dist"), 2, 4), "station distance"),
        badge("HIST=" + num(sum(c, "hist"), 2, 4), "station history"),
        el("span"));
    }
    p.append(g);
    return p;
  }
  async function identBlock(r) {
    const id = r.id, v = r.v;
    const byId = await NX.loadStations();
    if (!L.rec || L.rec.id !== id) return;
    const w = r.why;
    const same = [...byId.values()].filter((s) => !s.deleted && s.freq === r.ch);
    const lab = (s) => `${s.area}${s.b1} ${s.name},${s.cc}`;
    const tip = "Identify the record as this station (sets B1 and NAVAREA to its own). The identification is marked \"forced ID\" when the message text does not support it.";
    const frag = document.createDocumentFragment();
    if (whyIsOpen(r) && w) frag.append(el("div", { class: "whywrap" }, whyPanel(w, byId)));
    // Override: any station of the frequency (in the info area, after the message ID)
    const other = document.createDocumentFragment();
    {
      const sel = el("select", { disabled: !admin(), title: "Any station of this frequency" }, el("option", { value: "", text: "any station…" }), el("option", { value: "re", text: "Identify again" }), el("option", { value: "-1", text: "UNID (keep unidentified)" }));
      for (const st of same.slice().sort((a, b) => a.area - b.area || a.b1.localeCompare(b.b1))) sel.append(el("option", { value: String(st.id), text: lab(st) }));
      const b = el("button", { text: "Use", disabled: !admin(), title: tip });
      b.onclick = () => { if (sel.value === "re") patch({ reident: true }); else if (sel.value) useCandidate(Number(sel.value)); };
      other.append(sel, b);
    }
    if (!L.rec || L.rec.id !== id || L.rec.v !== v) return;
    $("rec-ident").replaceChildren(frag);
    const ovr = $("rec-ovr"); if (ovr) ovr.replaceChildren(other);
  }

  // The server sets B1 and NAVAREA from the station and remembers the choice (several stations can share all three)
  function useCandidate(sid) { patch({ station: sid }); }

  // a record as returned by PATCH (the full record) in the shape of a list row
  const rowOf = (r, old) => ({ ...old, id: r.id, v: r.v, ch: r.ch, rx: Date.parse(r.rx) || old.rx, kind: r.kind, b1: r.b1, b2: r.b2, ser: r.ser, area: r.area, sid: r.sid, st: r.st, q: r.q, km: r.km || 0, brg: r.brg || 0, cmt: r.cmt, man: r.man, im: r.im, sc: r.sc || 0 });
  async function patch(fields) {
    if (!L.rec) return;
    try {
      const saved = await api("PATCH", "/api/messages/" + L.rec.id, { v: L.rec.v, ...fields });
      const i = idxOf(saved.id);
      if (i >= 0) L.cache.set(i, rowOf(saved, L.cache.get(i)));
    } catch (e) { alert(e.message); }
    await locate(); // the edit may have taken the record out of the filtered list
    if (await advanceIfGone()) return;
    select(L.selId, true);
  }
  // "advance on removal" (Review): a record that an edit took out of the list being reviewed is left like a deleted one,
  // the next record in the direction of travel is shown (or the end of the list)
  const ADV = "nx-review-advance";
  $("rv-adv").checked = localStorage.getItem(ADV) === "1";
  $("rv-adv").addEventListener("change", () => { try { localStorage.setItem(ADV, $("rv-adv").checked ? "1" : "0"); } catch (e) { /* private mode */ } });
  async function advanceIfGone() {
    if (!$("rv-adv").checked || !L.gone || L.end || !rvActive()) return false;
    const S = L.scope, d = L.dir || 1;
    if (canStep(d)) { await step(d); return true; }
    if (S) { const k = S.k; await showEnd(d > 0 ? k + 1 : k, "End of selection"); } // (the record stays in the selection)
    else await showEnd(d > 0 ? L.total : 0);
    return true;
  }

  // ---- the record pop-up: opened by double-click or Enter, the arrows step through the (filtered) list as shown ----
  const dlg = $("log-dlg");
  // ---- the cursor: which record is current and where it is in the list (used by the table keys, the pop-up arrows, delete and undo) ----
  // Where the current record is in the list now. When an edit took it out of the filtered list (L.gone) the position is the
  // gap it left: stepping forward then goes to the record that moved into the gap, stepping back to the one before it, so
  // none of the original neighbours is skipped.
  const pos = () => (L.selId && L.anchor >= 0 ? L.anchor : (() => { const i = idxOf(L.selId); return i >= 0 ? i : L.anchor; })());
  async function locate() {
    const i = pos();
    if (!L.selId || i < 0) { if (!L.end) L.gone = false; return; } // (at the end of the list the gap is the position)
    const from = Math.max(0, i - 3);
    try {
      const j = await fetchRange(from, 7);
      L.total = j.total;
      const k = j.records.findIndex((r) => r.id === L.selId);
      if (k >= 0) { L.anchor = from + k; L.gone = false; } else { L.anchor = Math.min(i, j.total); L.gone = true; }
    } catch (e) { /* keep what we know */ }
  }
  // may the pop-up step in direction d (+1 = down the list as shown)?
  function canStep(d) {
    const S = L.scope;
    if (S) { const k = S.k, n = S.items.length; return S.gap ? (d > 0 ? k < n : k - 1 >= 0) : k + d >= 0 && k + d < n; }
    const i = pos(), n = L.total;
    if (i < 0) return false;
    return L.gone ? (d > 0 ? i < n : i - 1 >= 0) : i + d >= 0 && i + d < n;
  }
  // left / right always mean earlier / later in time, whichever way the list is sorted
  const earlier = () => (newestFirst() ? 1 : -1);
  function updateNav() {
    const S = L.scope;
    if (S) {
      const rk = newestFirst() ? S.items.length - S.k : S.k + 1;
      $("rec-title").textContent = L.rec && !L.end ? `${L.rec.kind} ${rk} of ${S.items.length} (selection)` : "";
      $("ld-prev").disabled = !canStep(earlier());
      $("ld-next").disabled = !canStep(-earlier());
      $("ld-report").disabled = $("ld-copy").disabled = L.end || !L.rec;
      syncDelete();
      return;
    }
    const i = pos(), n = L.total;
    const rank = newestFirst() ? n - i : i + 1; // counted in time, whichever way the list is sorted: the newest record is "n of n"
    const where = i >= 0 && n && !L.gone ? ` ${rank} of ${n}${filterOn() ? " (filtered)" : ""}` : L.gone ? " (no longer in the filtered list)" : "";
    $("rec-title").textContent = L.rec ? `${L.rec.kind}${where}` : "";
    $("ld-prev").disabled = !canStep(earlier());
    $("ld-next").disabled = !canStep(-earlier());
    $("ld-report").disabled = $("ld-copy").disabled = L.end || !L.rec;
    syncDelete();
  }
  // (not while all the text is shown reversed: it is too easy to forget that, and to take the message for garbage)
  function syncDelete() {
    const rev = $("rec-showrev").checked;
    $("ld-delete").disabled = !admin() || rev || L.end;
    $("ld-cut").hidden = !admin(); $("ld-cut").disabled = !admin() || L.end || !L.rec || (L.rec.lines || []).length < 2;
    $("ld-delete").title = rev ? "Not while \"reverse all text\" is checked" : "Delete this record.\nIt is saved first: the undo button brings it back.\nKey: Delete";
  }
  // The Review body (#rv-body) lives in the Review tab. When the tab is not on screen, the pop-up borrows it, and gives it back on close.
  // In the tab it follows the record selected in the Log; in the pop-up it is the one record being read.
  const rvBody = $("rv-body");
  const rvActive = () => dlg.open || NX.shown("review");
  // The records to read one after another when several are selected, in list order. A snapshot: the selection in the table can change meanwhile.
  async function scopeItems(set) {
    const known = new Map();
    for (const [i, r] of L.cache) if (set.has(r.id) && !L.gone) known.set(r.id, i);
    const missing = [...set].filter((id) => !known.has(id));
    if (missing.length && missing.length <= 40) { // a few: ask where each is
      await Promise.all(missing.map(async (id) => { const it = { id, i: -1 }; await freshIndex(it); if (it.i >= 0) known.set(id, it.i); }));
    } else if (missing.length) { // many (Select all): read through the list
      for (let off = 0; off < L.total && known.size < set.size; off += 500) {
        const r = await fetchRange(off, 500);
        r.records.forEach((m, k) => { if (set.has(m.id)) known.set(m.id, off + k); });
      }
    }
    return [...known].map(([id, i]) => ({ id, i })).sort((a, b) => a.i - b.i);
  }
  async function openDialog() {
    if (!L.selId) return;
    L.scope = null;
    if (L.sel.size > 1) {
      const items = await scopeItems(L.sel);
      if (items.length) {
        const k = Math.max(0, items.findIndex((x) => x.id === L.selId));
        L.scope = { items, k, gap: false, removed: new Set() };
        L.selId = items[k].id; L.anchor = items[k].i; L.gone = false;
      }
    }
    L.dir = 1;
    if (!NX.shown("review") && !dlg.open) { $("rv-host").append(rvBody); dlg.showModal(); }
    else if (!dlg.open) $("rec-text").focus({ preventScroll: true });
    updateNav();
    if (L.scope) { scrollToIndex(L.anchor); select(L.selId, true); }
    else if (!L.rec || L.rec.id !== L.selId) select(L.selId, true); // the pane may still show an older record
  }
  // where a record of the selection is in the list now (new records may have shifted it); for scrolling the table to it
  async function freshIndex(it) {
    try { const p = params(); p.set("order", $("n-order").value); p.set("id", it.id); const r = await api("GET", "/api/messages/locate?" + p); if (r.index >= 0) it.i = r.index; } catch (e) { /* keep it */ }
  }
  let stepping = false;
  async function step(d) {
    if (stepping) return;
    stepping = true;
    try {
      const S = L.scope;
      if (S) {
        if (!canStep(d)) { updateNav(); return; }
        const to = S.gap ? (d > 0 ? S.k : S.k - 1) : S.k + d, it = S.items[to];
        S.k = to; S.gap = false; L.dir = d; L.gone = false; L.end = false;
        await freshIndex(it); L.anchor = it.i;
        scrollToIndex(it.i); select(it.id, true);
        return;
      }
      await locate(); // (asks the server: the cached rows may be out of date after an edit)
      if (!canStep(d)) { updateNav(); return; }
      const i = pos(), to = L.gone ? (d > 0 ? i : i - 1) : i + d;
      const j = await fetchRange(to, 1), r = j.records[0];
      if (!r) return;
      L.dir = d; L.gone = false; L.anchor = to; L.cache.set(to, r);
      scrollToIndex(to);
      select(r.id);
    } finally { stepping = false; }
  }
  $("ld-prev").onclick = () => step(earlier());
  $("ld-next").onclick = () => step(-earlier());
  $("ld-close").onclick = () => dlg.close();
  dlg.addEventListener("close", () => {
    $("tab-review").append(rvBody); L.scope = null;
    if (L.end) { L.end = false; L.gone = false; $("rec-text").classList.remove("endlist"); }
    sc.focus({ preventScroll: true }); render();
  });
  rvBody.addEventListener("focusout", () => setTimeout(() => { // a redraw that waited for a field to be left (reloadRecord)
    if (L.reloadLater && !editingInfo()) { const id = L.reloadLater; L.reloadLater = 0; if (id === L.selId) reloadRecord(id); }
  }, 0));
  rvBody.addEventListener("keydown", (e) => {
    if (e.ctrlKey || e.altKey || e.metaKey || /INPUT|SELECT|TEXTAREA/.test(e.target.tagName)) return;
    if (e.key === "ArrowLeft") { e.preventDefault(); step(earlier()); }
    else if (e.key === "ArrowRight") { e.preventDefault(); step(-earlier()); }
  });
  dlg.addEventListener("mousedown", (e) => { if (e.target === dlg) dlg.close(); }); // a click on the backdrop
  $("n-open").onclick = openDialog;
  NX.tabs.review = () => { updateNav(); };

  const tbody = document.querySelector("#log-table tbody");
  // ---- clicking rows: select, ctrl-click for several, shift-click for a range ----
  tbody.addEventListener("click", (e) => {
    const tr = e.target.closest("tr[data-id]");
    if (!tr) return;
    const id = Number(tr.dataset.id), i = Number(tr.dataset.i);
    L.scope = null;
    sc.focus({ preventScroll: true });
    // Alt-click: this record goes into the report; the selection stays as it is
    if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) { e.preventDefault(); addToReport([id]); return; }
    // a double-click opens the record. (The rows are rebuilt on the first click, so the browser's dblclick event is not used.)
    if (e.detail === 2 && !e.shiftKey && !e.ctrlKey && !e.metaKey) {
      window.getSelection().removeAllRanges();
      L.anchor = i; L.sel = new Set([id]); L.selId = id;
      openDialog();
      return;
    }
    if (e.ctrlKey || e.metaKey) {
      if (L.sel.has(id)) L.sel.delete(id); else L.sel.add(id);
      L.anchor = i; L.selId = L.sel.has(id) ? id : [...L.sel].pop() || 0;
      render(); if (L.selId) select(L.selId, true); else select(0);
      return;
    }
    if (e.shiftKey && L.anchor >= 0) {
      const a = Math.min(L.anchor, i), b = Math.max(L.anchor, i);
      L.sel = new Set();
      for (let k = a; k <= b; k++) { const r = L.cache.get(k); if (r) L.sel.add(r.id); }
      L.selId = id; render(); select(id, true);
      return;
    }
    L.anchor = i; select(id);
  });

  // ---- right-click menu of the list: everything that can be done with the record (or the selected records) ----
  // Shift + right-click gives the browser's own menu. The Menu key (or Shift-F10) opens this one at the selected row.
  const ctx = el("div", { class: "ctx", role: "menu", hidden: true });
  document.body.append(ctx);
  const ctxClose = () => { if (!ctx.hidden) { ctx.hidden = true; ctx.replaceChildren(); } };
  async function copyText(text) {
    try { await navigator.clipboard.writeText(text); return; } catch (e) { /* not a secure page: the old way */ }
    const ta = el("textarea", { class: "clipbuf" }); ta.value = text; document.body.append(ta); ta.select();
    try { document.execCommand("copy"); } catch (e) { /* nothing more to try */ }
    ta.remove();
  }
  // the text of a record as the message has it: without the date, time and quality in front of each line, the operator's revisions applied
  // the lines of the message as the program reads it. A Chinese message (486 kHz) is stored as letters; its characters are in the
  // corrected text, which has its own line breaks, so that is what is copied for it
  const CJK = /[\u2e80-\u9fff\uf900-\ufaff\uff00-\uffef\u3000-\u303f]/;
  const chineseLines = (r) => (r.cor && CJK.test(r.cor) ? r.cor.split("\n") : null);
  const effLines = (r) => chineseLines(r) || (r.eff || r.lines.map((l) => l.x));
  const plainText = (r, join) => {
    const ls = effLines(r).map((x) => (join ? x.trim() : x));
    let out;
    if (!join) out = ls.join("\n");
    else { // one paragraph: a space between lines, none where a Chinese character meets the line break
      out = ls.filter((x) => x !== "").reduce((acc, x) => (acc === "" ? x : acc + (CJK.test(acc.slice(-1)) || CJK.test(x[0]) ? "" : " ") + x), "");
    }
    return out.replace(/\s+$/, "");
  };
  const stampedText = (r) => {
    const ls = effLines(r), out = r.lines.map((l, i) => NX.lineText({ t: Date.parse(l.t), q: l.q, x: ls[i] === undefined ? l.x : ls[i] }));
    for (let i = r.lines.length; i < ls.length; i++) out.push(ls[i]); // (more lines than were received: a Chinese text is wrapped anew)
    return out.join("\n").replace(/\s+$/, "");
  };
  const copyDone = (btn) => {
    const lab = btn && (btn.querySelector("span") || btn); // (a toolbar button keeps its icon; its label says it for a moment)
    if (lab) { const t = lab.dataset.t || lab.textContent; lab.dataset.t = t; lab.textContent = "copied"; setTimeout(() => { lab.textContent = t; }, 1200); }
  };
  const copyPlain = async (btn, join) => { if (!L.rec) return; await copyText(plainText(L.rec, join)); copyDone(btn); };
  const copyAll = async (btn) => { if (!L.rec) return; await copyText(stampedText(L.rec)); copyDone(btn); };
  function ctxBuild(ids) {
    const one = ids.length === 1, rec = one && L.rec && L.rec.id === ids[0] ? L.rec : null, adm = admin();
    const n = ids.length > 1 ? ` (${ids.length} records)` : "";
    const rows = [];
    const item = (text, key, fn, off, tip) => rows.push({ text, key, fn, off: !!off, tip });
    const sep = () => { if (rows.length && rows[rows.length - 1].sep !== true) rows.push({ sep: true }); };
    item(one ? "Review" : "Review selected" + n, "Enter", () => openDialog());
    item("Add to report" + n, "Alt-click", () => addToReport(ids));
    item(one ? "Copy record number" : "Copy record numbers", "", () => copyText(ids.map((i) => NX.hex(i)).join(" ")));
    item("Copy message text", "", () => copyPlain(), !rec, one ? "Without the date and time of each line" : "Select one record");
    item("Copy text with time stamps", "", () => copyAll(), !rec, one ? "" : "Select one record");
    // identification: only for one record, and for administrators
    const why = rec && rec.why;
    sep();
    item("Identify again", "", () => patch({ reident: true }), !one || !adm || !rec, adm ? "" : "Administrators only");
    const cands = why ? why.cands.filter((c) => !c.chosen).sort((a, b) => b.score - a.score).slice(0, 3) : [];
    for (const c of cands) item(`Use ${c.label}`, c.score.toFixed(1) + " pts", () => useCandidate(c.id), !adm, adm ? "Identify the record as this station" : "Administrators only");
    if (rec && rec.sid) item("Keep unidentified", "", () => useCandidate(-1), !adm, adm ? "" : "Administrators only");
    sep();
    item("Undo", "Ctrl-Z", () => $("n-undo").click(), $("n-undo").disabled);
    item("Delete" + n, "Delete", () => $("n-delete").click(), $("n-delete").disabled, adm ? "" : "Administrators only");
    sep();
    item("Columns\u2026", "", () => G.menu(ctxAt.x, ctxAt.y));
    item("Select all", "Ctrl-A", () => document.dispatchEvent(new KeyboardEvent("keydown", { key: "a", ctrlKey: true, bubbles: true, cancelable: true })));
    ctxRender(rows, () => sc.focus({ preventScroll: true }));
  }
  // the menu's rows: {text, key, fn, off, tip}, {sep: true}, or a tick item {text, check: true, on, fn}; back() gives the
  // focus back to where the menu was opened from
  function ctxRender(rows, back) {
    while (rows.length && rows[rows.length - 1].sep) rows.pop();
    ctx.replaceChildren(...rows.map((r) => {
      if (r.sep) return el("hr", { role: "separator" });
      if (r.head) return el("div", { class: "ctxh", text: r.text });
      const b = el("button", { type: "button", role: r.check ? "menuitemcheckbox" : "menuitem", disabled: r.off, title: r.tip || "" },
        el("span", { text: (r.check ? (r.on ? "\u2713 " : "\u2003") : "") + r.text }), el("span", { class: "k", text: r.key || "" }));
      if (r.check) b.setAttribute("aria-checked", r.on ? "true" : "false");
      b.onclick = (e) => { ctxClose(); back(); r.fn(e); };
      return b;
    }));
  }
  let ctxAt = { x: 0, y: 0 };
  function ctxShow(x, y) {
    ctxAt = { x, y };
    ctx.hidden = false;
    const w = ctx.offsetWidth, h = ctx.offsetHeight;
    ctx.style.left = Math.max(4, Math.min(x, window.innerWidth - w - 4)) + "px";
    ctx.style.top = Math.max(4, Math.min(y, window.innerHeight - h - 4)) + "px";
    const first = ctx.querySelector("button:not(:disabled)"); if (first) first.focus({ preventScroll: true });
  }
  $("logscroll").addEventListener("contextmenu", async (e) => {
    if (e.shiftKey) return; // the browser's menu
    let tr = e.target.closest("tr[data-id]"), x = e.clientX, y = e.clientY;
    if (!tr) {
      // the Menu key: the selected row, or nothing
      if (e.clientX || e.clientY || !L.selId) return;
      tr = tbody.querySelector(`tr[data-id="${L.selId}"]`);
      if (!tr) return;
      const b = tr.getBoundingClientRect(); x = b.left + 40; y = b.bottom;
    }
    e.preventDefault();
    const id = Number(tr.dataset.id), i = Number(tr.dataset.i);
    if (!L.sel.has(id)) { L.anchor = i; await select(id); } // a click on a record outside the selection selects it, as in a file manager
    document.body.append(ctx);
    ctxBuild(L.sel.size > 1 ? [...L.sel] : [id]);
    ctxShow(x, y);
  });
  ctx.addEventListener("keydown", (e) => {
    const bs = [...ctx.querySelectorAll("button:not(:disabled)")], k = bs.indexOf(document.activeElement);
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); ctxClose(); sc.focus({ preventScroll: true }); }
    else if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); if (bs.length) bs[(k + (e.key === "ArrowDown" ? 1 : -1) + bs.length) % bs.length].focus(); }
    else if (e.key === "Home" || e.key === "End") { e.preventDefault(); if (bs.length) bs[e.key === "Home" ? 0 : bs.length - 1].focus(); }
    else if (e.key === "Tab") { ctxClose(); }
  });
  document.addEventListener("pointerdown", (e) => { if (!ctx.hidden && !ctx.contains(e.target)) ctxClose(); }, true);
  document.addEventListener("contextmenu", (e) => { if (!ctx.hidden && !ctx.contains(e.target) && !$("logscroll").contains(e.target)) ctxClose(); }, true);
  window.addEventListener("blur", ctxClose); window.addEventListener("resize", ctxClose);
  $("logscroll").addEventListener("scroll", ctxClose, { passive: true });

  // ---- the Review's menu: right-click anywhere in it (not in a field), the Menu key, or its "more" button ----
  // Everything that can be done with the record on show. Shift + right-click gives the browser's own menu.
  const tick = (id) => ({ check: true, on: $(id).checked, fn: () => { $(id).checked = !$(id).checked; $(id).dispatchEvent(new Event("change")); } });
  function rvMenu(x, y) {
    const r = L.rec && !L.end ? L.rec : null, adm = admin(), rows = [];
    const item = (text, key, fn, off, tip) => rows.push({ text, key, fn, off: !!off, tip });
    const sep = () => { if (rows.length && rows[rows.length - 1].sep !== true) rows.push({ sep: true }); };
    const onlyAdm = adm ? "" : "Administrators only";
    item("Earlier record", "\u2190", () => step(earlier()), !canStep(earlier()));
    item("Later record", "\u2192", () => step(-earlier()), !canStep(-earlier()));
    sep();
    const selText = String(window.getSelection());
    if (selText && $("rec-text").contains(window.getSelection().anchorNode)) item("Copy selected text", "Ctrl-C", () => copyText(selText));
    item("Copy message text", "", () => copyPlain($("ld-copy")), !r, "Without the date, time and quality of each line");
    item("Copy text as one paragraph", "Shift-click", () => copyPlain($("ld-copy"), true), !r);
    item("Copy text with time stamps", "", () => copyAll(), !r);
    item("Copy record number", "", () => copyText(NX.hex(r.id)), !r);
    item("Add to report", "", () => addToReport([r.id]), !r);
    sep();
    const cands = r && $("rec-cand").checked ? pendingCands(r) : [], nc = cands.reduce((a, l) => a + l.length, 0);
    if (!$("rev-apply").disabled) item("Accept the reversal in the box", "", () => $("rev-apply").click());
    if (nc) item(`Accept all reversal candidates (${nc})`, "", () => $("rev-sug").querySelector("button").click(), !adm, onlyAdm);
    if (r && r.rev && r.rev.length) item("Put back all received text", "", () => patch({ rev: { op: "clear" } }), !adm, "Undo every reversal the operator accepted in this record" + (adm ? "" : " (administrators only)"));
    sep();
    const why = r && r.why, wb = $("rec-info").querySelector(".whybtn");
    if (wb) rows.push({ text: "Why? (how the station was worked out)", check: true, on: whyIsOpen(r), fn: () => wb.click() });
    item("Identify again", "", () => patch({ reident: true }), !r || !adm, onlyAdm);
    const best = why ? why.cands.filter((c) => !c.chosen).sort((a, b) => b.score - a.score).slice(0, 3) : [];
    for (const c of best) item(`Use ${c.label}`, c.score.toFixed(1) + " pts", () => useCandidate(c.id), !adm, adm ? "Identify the record as this station" : onlyAdm);
    if (r && r.sid) item("Keep unidentified", "", () => useCandidate(-1), !adm, onlyAdm);
    const ins = $("rec-info").querySelectorAll("input");
    item("Set B1 / NAVAREA\u2026", "", () => { const i = $("rec-info").querySelector("input.mini"); if (i) { i.focus(); i.select(); } }, !r || !adm, onlyAdm);
    item("Edit comment\u2026", "", () => { const i = [...ins].find((x) => !x.classList.contains("mini")); if (i) i.focus(); }, !r || !adm, onlyAdm);
    item("Other station\u2026", "", () => { const s = $("rec-info").querySelector(".ovr select"); if (s) { s.focus(); if (s.showPicker) try { s.showPicker(); } catch (e) { /* not from here */ } } }, !r || !adm, onlyAdm);
    sep();
    item("Cut in two\u2026", "", () => $("ld-cut").click(), $("ld-cut").disabled || $("ld-cut").hidden, adm ? "" : onlyAdm);
    item("Undo", "Ctrl-Z", () => $("ld-undo").click(), $("ld-undo").disabled);
    item("Delete", "Delete", () => $("ld-delete").click(), $("ld-delete").disabled, $("ld-delete").disabled && adm && $("rec-showrev").checked ? "Not while \"reverse all text\" is ticked" : onlyAdm);
    sep();
    rows.push({ text: "Show autocorrections", ...tick("rec-cor") });
    rows.push({ text: "Show reversal candidates", ...tick("rec-cand") });
    rows.push({ text: "Mark ZCZC / NNNN", ...tick("rec-zap") });
    rows.push({ text: "Reverse all text", ...tick("rec-showrev") });
    rows.push({ text: "Advance on removal", ...tick("rv-adv") });
    if (dlg.open) { sep(); item("Close", "Esc", () => dlg.close()); }
    (dlg.open ? dlg : document.body).append(ctx); // (a modal pop-up is drawn above everything outside it)
    ctxRender(rows, () => { if (rvActive()) $("rec-text").focus({ preventScroll: true }); });
    ctxShow(x, y);
  }
  rvBody.addEventListener("contextmenu", (e) => {
    if (e.shiftKey || /INPUT|SELECT|TEXTAREA|OPTION/.test(e.target.tagName) || ctx.contains(e.target)) return; // (fields: the browser's menu, to paste and so on)
    e.preventDefault();
    let x = e.clientX, y = e.clientY;
    if (!x && !y) { const b = $("rec-text").getBoundingClientRect(); x = b.left + 40; y = b.top + 20; } // the Menu key
    rvMenu(x, y);
  });
  $("rv-more").onclick = () => { const b = $("rv-more").getBoundingClientRect(); rvMenu(b.left, b.bottom + 2); };
  // the view panel: how the message is shown (its check boxes keep their own handlers)
  const vp = $("rv-viewp");
  const vpShow = (on) => { if (on) NX.floatPanel(vp, $("rv-view")); else vp.hidden = true; $("rv-view").setAttribute("aria-expanded", String(on)); $("rv-view").classList.toggle("on", on); };
  window.addEventListener("resize", () => { if (!vp.hidden) vpShow(false); });
  document.addEventListener("scroll", (e) => { if (!vp.hidden && !vp.contains(e.target) && !NX.floatOpened(vp)) vpShow(false); }, true);
  dlg.addEventListener("close", () => vpShow(false));
  $("rv-view").onclick = () => vpShow(vp.hidden);
  document.addEventListener("pointerdown", (e) => { if (!vp.hidden && !vp.contains(e.target) && !$("rv-view").contains(e.target)) vpShow(false); }, true);
  vp.addEventListener("keydown", (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); vpShow(false); $("rv-view").focus(); } });

  // ---- Ctrl-A: every record of the (filtered) list ----
  let selAllBusy = false;
  document.addEventListener("keydown", async (e) => {
    if (!(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== "a" || e.altKey || NX.state.tab !== "log" || dlg.open || document.querySelector("dialog[open]")) return;
    if (/INPUT|SELECT|TEXTAREA/.test(document.activeElement.tagName)) return; // (selects the text there)
    e.preventDefault();
    if (selAllBusy || !L.total) return;
    selAllBusy = true;
    try {
      const gen = L.gen, all = new Set();
      for (let off = 0; off < L.total; off += 500) { // (the server gives at most 500 at a time)
        const r = await fetchRange(off, 500);
        for (const m of r.records) all.add(m.id);
      }
      if (gen !== L.gen) return; // the list changed meanwhile
      L.sel = all; if (!L.selId || !all.has(L.selId)) L.selId = [...all][0] || 0;
      render();
    } catch (err) { /* ignore */ } finally { selAllBusy = false; }
  });

  // ---- keyboard: one line, a page, the ends ----
  document.addEventListener("keydown", (e) => {
    if (NX.state.tab !== "log" || dlg.open || /INPUT|SELECT|TEXTAREA|BUTTON/.test(document.activeElement.tagName) || e.ctrlKey || e.altKey || e.metaKey) return;
    if (e.key === "Enter") { if (L.selId) { e.preventDefault(); openDialog(); } return; }
    const cur = L.selId ? pos() : -1, page = Math.max(1, visRows() - 1);
    const g = L.gone ? 1 : 0; // the selected record left the list: its place is a gap, the record after it is at the same index
    const to = { ArrowDown: cur + 1 - g, ArrowUp: cur - 1, PageDown: cur + page - g, PageUp: cur - page, Home: 0, End: L.total - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    if (cur < 0) { selectIndex(Math.floor(sc.scrollTop / ROW) + 1); return; }
    selectIndex(to);
  });

  // ---- keys for the records: Delete, Ctrl-Z (undo). With the pop-up open they concern the record it shows. (Alt-click on a row adds it to the report.) ----
  // (what the buttons do; nothing happens when a button is disabled, in a text box, or while another pop-up is open)
  document.addEventListener("keydown", (e) => {
    const inRv = !!(e.target.closest && e.target.closest("#rv-body")); // (the Review tab: its keys concern the record it shows)
    if ((NX.state.tab !== "log" && !inRv) || e.defaultPrevented) return;
    const open = document.querySelector("dialog[open]");
    if (open && open !== dlg) return;
    const t = e.target;
    if (/INPUT|SELECT|TEXTAREA/.test(t.tagName) || t.isContentEditable) return; // (the text there has its own Delete and undo)
    const pop = !!open || inRv;
    let b = null;
    if (e.key === "Delete" && !e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey) b = $(pop ? "ld-delete" : "n-delete");
    else if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "z") b = $(pop ? "ld-undo" : "n-undo");
    if (!b || b.disabled || b.hidden) return;
    e.preventDefault();
    b.click();
  });


  // ---- navigation and filters ----
  // the two order buttons: chronological (newest last) or reverse (newest first); #n-order holds the choice
  const syncOrder = () => { for (const [id, v] of [["n-chrono", "oldest"], ["n-reverse", "newest"]]) { const on = $("n-order").value === v; $(id).classList.toggle("on", on); $(id).setAttribute("aria-pressed", on ? "true" : "false"); } };
  const setOrder = (v) => { if ($("n-order").value === v) return; $("n-order").value = v; syncOrder(); reload(); };
  $("n-chrono").onclick = () => setOrder("oldest");
  $("n-reverse").onclick = () => setOrder("newest");
  syncOrder();
  $("n-latest").onclick = () => { $("n-date").value = ""; jumpLatest(); if (L.total) selectIndex(newestFirst() ? 0 : L.total - 1); };
  $("n-date").onchange = gotoDate; // picking or typing a date goes there at once
  $("n-date").onkeydown = (e) => { if (e.key === "Enter") gotoDate(); };
  // the filter is edited in a pop-up: Apply (or Enter) uses the settings, Cancel (or Esc) puts the old ones back, Clear empties the boxes
  const fdlg = $("f-dlg");
  const snap = () => ({ v: ids.map((k) => $("f-" + k).value), x: EXTRA.map((k) => $("f-" + k).value), u: $("f-unid").checked, o: $("f-omit").checked, n: $("f-inv").checked });
  let before = snap();
  const restore = (s) => { ids.forEach((k, i) => { if (PICK[k]) setPick(k, s.v[i]); else $("f-" + k).value = s.v[i]; }); EXTRA.forEach((k, i) => { $("f-" + k).value = s.x[i]; }); tzWas = $("f-tz").value; delete kept.from; delete kept.to; decorate(); $("f-unid").checked = s.u; $("f-omit").checked = s.o; $("f-inv").checked = !!s.n; try { preMark(); } catch (e) { /* before the presets are set up */ } };
  const applyDlg = () => { for (const k of Object.keys(PICK)) fixEmpty(k); if (!$("f-on").checked && summaryText(true)) $("f-on").checked = true; fdlg.close(); reload(); indicate(); };
  $("f-edit").onclick = () => { before = snap(); fdlg.showModal(); preLoad(); loadZone().then(refreshAll).then(preMark); };
  fdlg.addEventListener("cancel", (e) => { e.preventDefault(); $("f-cancel").click(); });
  $("f-cancel").onclick = () => { restore(before); fdlg.close(); indicate(); };
  $("f-apply").onclick = applyDlg;
  $("f-on").onchange = () => { reload().then(indicate); };
  $("f-btn").onclick = () => { $("f-on").checked = !$("f-on").checked; $("f-on").onchange(); indicate(); };
  $("f-clear").onclick = () => { for (const k of ids) { if (PICK[k]) setPick(k, ""); else $("f-" + k).value = ""; } for (const k of ["fromd", "fsun", "tod", "tsun"]) $("f-" + k).value = ""; delete kept.from; delete kept.to; decorate(); $("f-unid").checked = false; $("f-omit").checked = false; $("f-inv").checked = false; $("f-prename").value = ""; indicate(); preMark(); };
  $("f-unid").addEventListener("change", () => { if ($("f-unid").checked) $("f-omit").checked = false; }); // UNID only and Omit UNID exclude each other
  $("f-omit").addEventListener("change", () => { if ($("f-omit").checked) $("f-unid").checked = false; });

  // ---- filter presets: 10 numbered buttons. A short press loads the preset into the dialog (to use it as the start of another one);
  // a press held for 0.6 s (or Shift-click) stores the filter as it stands in the dialog, with the name typed beside the buttons;
  // Alt-click empties the slot. The Log tab's list applies a preset in one step. They live on the server, so every browser sees the
  // same ones; viewers can recall but not store. A relative date or time is stored as its words (today-1, sunset-1h), not as the
  // date it showed, so recalling a preset on another day means that day.
  const LONG = 600;
  const presetNow = () => {
    const v = {}; for (const k of ids) v[k] = $("f-" + k).value.trim();
    const loc = isLocal();
    const end = (k) => { const c = REL[k], d = loc ? $(c.d).value : "", sn = loc ? $(c.s).value : ""; return { date: d ? "" : v[k], time: sn ? "" : v[k + "t"], d, s: sn }; };
    return { version: 1, zone: loc ? "local" : "utc", from: end("from"), to: end("to"), freq: v.freq, rcv: v.rcv, area: v.area, b1: v.b1, kind: v.kind, text: v.text, kmin: v.kmin, kmax: v.kmax, unid: $("f-unid").checked, omit: $("f-omit").checked, inv: $("f-inv").checked };
  };
  const nowKey = () => canon(presetNow()) + (Object.keys(PICK).some((k) => pickBoxes(k).every((x) => !x.checked)) ? "!" : ""); // "!": a list with nothing ticked never matches
  const canon = (f) => JSON.stringify([f.zone, [f.from.date, f.from.time, f.from.d, f.from.s], [f.to.date, f.to.time, f.to.d, f.to.s], f.freq, f.rcv, f.area, f.b1, f.kind, f.text, f.kmin, f.kmax, !!f.unid, !!f.omit, !!f.inv]);
  const presetDescribe = (f) => {
    const parts = [], list = (x) => x.replace(/,/g, ", ");
    if (f.freq) parts.push("Frequency " + list(f.freq)); if (f.rcv) parts.push("Channel " + list(f.rcv));
    if (f.area) parts.push("NAVAREA " + list(f.area)); if (f.b1) parts.push("ID letter " + list(f.b1)); if (f.kind) parts.push("Kind " + list(f.kind));
    const t = (e) => { const d = e.d || e.date, tm = e.s || e.time; return d ? d + (tm ? " " + tm : "") : "…"; };
    if (f.from.d || f.from.date || f.to.d || f.to.date) parts.push("Dates " + t(f.from) + " to " + t(f.to) + (f.zone === "local" ? " local" : " UTC"));
    if (f.kmin || f.kmax) parts.push("Distance " + (f.kmin || "0") + "–" + (f.kmax || "∞") + " km");
    if (f.unid) parts.push("UNID only"); if (f.omit) parts.push("UNID omitted"); if (f.inv) parts.push("inverted polarity");
    if (f.text) parts.push("Body text “" + f.text + "”");
    return parts.join(" · ") || "no filters (all records)";
  };
  const preBtns = [];
  const preName = (i) => (PRE.slots[i] && PRE.slots[i].name) || "Preset " + (i + 1);
  function preMark() { // which slots hold something, and which one is what the dialog shows now
    const now = nowKey();
    preBtns.forEach((b, i) => {
      const f = PRE.slots[i];
      b.classList.toggle("full", !!f);
      b.classList.toggle("on", !!f && canon(f) === now);
      b.title = f ? preName(i) + "\n" + presetDescribe(f) : (i + 1) + ": empty";
      b.title += admin() ? "\nClick: load it here \u00b7 hold, or Shift-click: store the filter shown here" + (f ? " \u00b7 Alt-click: empty it" : "") : "\nClick: load it here";
      b.setAttribute("aria-label", f ? preName(i) + ": " + presetDescribe(f) : "Preset " + (i + 1) + ", empty");
    });
    $("f-prename").disabled = !admin();
    selSync();
  }
  // the Log tab's list: the stored presets by name; the one that matches the filter in use is selected, "custom" says none does
  function selSync() {
    const sel = $("f-presel"), on = $("f-on").checked, now = nowKey();
    const used = PRE.slots.map((f, i) => (f ? i : -1)).filter((i) => i >= 0);
    const cur = on ? used.find((i) => canon(PRE.slots[i]) === now) : undefined;
    sel.replaceChildren(new Option(on && cur === undefined ? "custom" : "presets\u2026", ""), ...used.map((i) => new Option(preName(i), String(i + 1))));
    sel.value = cur === undefined ? "" : String(cur + 1);
    sel.disabled = used.length === 0;
    sel.title = used.length ? "Apply a stored filter preset" : "No presets are stored yet: set a filter in edit, then hold a preset button";
  }
  function preNote(text, undo) {
    const m = $("f-premsg"), id = ++PRE.note;
    m.textContent = text;
    if (undo) { const b = el("button", { type: "button", text: "undo" }); b.onclick = () => { m.textContent = ""; undo(); }; m.append(b); }
    setTimeout(() => { if (id === PRE.note) m.textContent = ""; }, 9000);
  }
  async function preLoad() {
    try { PRE.slots = (await api("GET", "/api/presets")).slots || []; } catch (e) { /* keep what is shown */ }
    preMark();
  }
  async function preWrite(n, f) { // f null: empty the slot
    const j = f ? await api("PUT", "/api/presets/" + n, f) : await api("DELETE", "/api/presets/" + n);
    PRE.slots = j.slots || PRE.slots; preMark();
  }
  async function preStore(n) {
    if (!admin()) return;
    const prev = PRE.slots[n - 1] || null;
    try {
      await preWrite(n, { ...presetNow(), name: $("f-prename").value.trim() });
      preNote("Stored in " + n + (prev ? " (replacing: " + presetDescribe(prev) + ")" : "") + ".", () => preWrite(n, prev).then(() => preNote("Put back."), (e) => preNote(e.message)));
    } catch (e) { preNote("Not stored: " + e.message); }
  }
  async function preLoadForm(n) { // put preset n into the dialog's fields (and its name into the name box)
    const f = PRE.slots[n - 1];
    if (!f) return false;
    const pick = [f.freq, f.rcv, f.area, f.b1, f.kind, f.text, f.from.date, f.from.time, f.to.date, f.to.time, f.kmin, f.kmax]; // in the order of `ids`
    restore({ v: pick, x: [f.zone, f.from.d, f.from.s, f.to.d, f.to.s], u: !!f.unid, o: !!f.omit, n: !!f.inv });
    $("f-prename").value = f.name || "";
    await refreshAll(); // the boxes show what the relative words mean today
    preMark();
    return true;
  }
  async function preUse(n) { // a short press: load it, so that it can be adjusted and stored as another preset; Apply uses it
    if (!(await preLoadForm(n))) preNote(admin() ? "Preset " + n + " is empty: hold the button to store the filter shown here." : "Preset " + n + " is empty.");
    else preNote(preName(n - 1) + " loaded.");
  }
  async function preApply(n) { // from the Log tab's list
    if (await preLoadForm(n)) applyDlg();
  }
  const prebox = $("f-prebtns");
  for (let n = 1; n <= 10; n++) {
    const b = el("button", { type: "button", text: String(n) });
    let timer = 0, held = false;
    const stop = () => { clearTimeout(timer); timer = 0; b.classList.remove("hold"); };
    b.addEventListener("pointerdown", (e) => {
      if (e.button !== 0 || !admin() || e.shiftKey || e.altKey) return;
      held = false; b.classList.remove("hold"); void b.offsetWidth; b.classList.add("hold"); // (restarts the fill)
      timer = setTimeout(() => { held = true; stop(); preStore(n); }, LONG);
    });
    for (const ev of ["pointerup", "pointerleave", "pointercancel"]) b.addEventListener(ev, stop);
    b.addEventListener("contextmenu", (e) => e.preventDefault()); // a held touch would otherwise open the browser's menu
    b.addEventListener("click", async (e) => {
      if (held) { held = false; return; } // the hold already stored it
      if (e.altKey) {
        if (!admin() || !PRE.slots[n - 1] || !confirm("Empty preset " + n + "?\n" + presetDescribe(PRE.slots[n - 1]))) return;
        const prev = PRE.slots[n - 1];
        try { await preWrite(n, null); preNote("Preset " + n + " emptied.", () => preWrite(n, prev).then(() => preNote("Put back."), (er) => preNote(er.message))); } catch (er) { preNote(er.message); }
      } else if (e.shiftKey) preStore(n);
      else preUse(n);
    });
    prebox.appendChild(b); preBtns.push(b);
  }
  fdlg.addEventListener("input", preMark); fdlg.addEventListener("change", preMark);
  $("f-presel").onchange = () => { const n = Number($("f-presel").value); if (n) preApply(n); else selSync(); };
  preLoad();
  // what the filter boxes say, in one line (also used when the filter is switched off)
  function summaryText() {
    const v = (k) => $("f-" + k).value.trim(), parts = [];
    if (v("freq")) parts.push("Frequency " + v("freq").replace(/,/g, ", "));
    if (v("rcv")) parts.push("Channel " + v("rcv").replace(/,/g, ", "));
    if (v("area")) parts.push("NAVAREA " + v("area").replace(/,/g, ", "));
    if (v("b1")) parts.push("ID letter " + v("b1").replace(/,/g, ", "));
    if (v("kind")) parts.push("Kind " + v("kind").replace(/,/g, ", "));
    if (v("from") || v("to") || (isLocal() && ($("f-fromd").value || $("f-tod").value))) {
      const t = (k) => { const c = REL[k], d = (isLocal() && $(c.d).value) || v(k), tm = (isLocal() && $(c.s).value) || (tmOk(v(k + "t")) ? v(k + "t") : ""); return d ? d + (tm ? " " + tm : "") : "\u2026"; };
      parts.push("Dates " + t("from") + " to " + t("to") + (isLocal() ? " local" : " UTC"));
    }
    if (v("kmin") || v("kmax")) parts.push("Distance " + (v("kmin") || "0") + "\u2013" + (v("kmax") || "\u221e") + " km");
    if ($("f-unid").checked) parts.push("UNID only");
    if ($("f-omit").checked) parts.push("UNID omitted");
    if ($("f-inv").checked) parts.push("inverted polarity");
    if (v("text")) parts.push("Body text \u201c" + v("text") + "\u201d");
    return parts.join(" \u00b7 ");
  }
  for (const k of [...ids, "unid", "omit", "inv"]) {
    const f = $("f-" + k);
    f.addEventListener("keydown", (e) => { if (e.key === "Enter") applyDlg(); });
    f.addEventListener("input", indicate);
    f.addEventListener("change", indicate);
  }
  // the filter indicator: what is applied, how much it hides, and what arrived since that the filter hides; the Log tab gets a dot
  function indicate() {
    try { selSync(); } catch (e) { /* not set up yet */ }
    const on = filterOn();
    const hid = Math.max(0, (L.la - L.lt) - L.hid0);
    $("f-ind").classList.toggle("on", on);
    $("f-stat").textContent = on ? `showing ${L.lt} of ${L.la}` + (hid ? ` \u00b7 +${hid} new hidden` : "") : "";
    $("f-btn").classList.toggle("on", $("f-on").checked); $("f-btn").setAttribute("aria-pressed", $("f-on").checked ? "true" : "false");
    const sum = summaryText();
    $("f-sum").textContent = !sum ? "No filters selected; all records are shown." : $("f-on").checked ? sum : ""; // switched off: do not show settings that are not in use
    $("f-sum").title = sum;
    $("filters").classList.toggle("active", on);
    $("tab-log").classList.toggle("filtering", on);
    const tab = document.querySelector("nav button[data-tab=log]");
    if (tab) { tab.classList.toggle("filtered", on); tab.title = on ? `A filter is applied in the Log tab (${L.lt} of ${L.la} records shown${hid ? `, ${hid} new hidden` : ""})` : ""; }
  }
  // delete records; from the pop-up the next record in the list is shown afterwards (or the pop-up closes)
  async function deleteSelected(fromDlg) {
    if (fromDlg === true && L.selId) L.sel = new Set([L.selId]); // the pop-up deletes the record it shows, nothing else
    if (!admin() || !L.sel.size) return;
    const S = fromDlg === true ? L.scope : null, sk = S ? S.k : -1;
    if (fromDlg !== true) L.scope = null;
    const list = [...L.sel], at = pos();
    if (fromDlg !== true && !confirm(list.length === 1 && L.rec ? `Delete record ${NX.hex(L.rec.id)} (${NX.stamp(Date.parse(L.rec.rx))}, ${L.rec.st})?\nUndo brings it back.` : `Delete ${list.length} records?\nUndo brings them back.`)) return;
    try { const r = await api("POST", "/api/messages/delete", { ids: list }); showUndo(r.undo); } catch (e) { alert(e.message); }
    L.sel = new Set(); L.selId = 0; L.rec = null; L.gone = false;
    const top = sc.scrollTop;
    L.gen++; L.cache.clear(); L.chunks.clear();
    try { const j = await fetchRange(0, 1); L.total = j.total; L.all = j.all; L.lt = j.total; L.la = j.all; } catch (e) { return; }
    sc.scrollTop = top; select(0);
    if (S && S === L.scope && rvActive()) {
      // reading the selection: the record leaves it, and the next one of the selection in the direction of travel is shown
      const gone = S.items.splice(sk, 1)[0];
      S.removed.add(gone.id);
      for (const it of S.items) if (it.i > gone.i) it.i--;
      L.sel = new Set(S.items.map((x) => x.id));
      const down = (L.dir || 1) > 0, nxt = down ? sk : sk - 1;
      if (nxt >= 0 && nxt < S.items.length) {
        S.k = nxt; S.gap = false; const it = S.items[nxt];
        await freshIndex(it); L.anchor = it.i; scrollToIndex(it.i); select(it.id, true);
      } else showEnd(down ? S.items.length : 0, "End of selection");
    } else if (dlg.open || (fromDlg === true && rvActive())) {
      // (the Review tab acts as the pop-up does)
      // the next record in the direction the pop-up was being stepped (down the list unless the last step was up), so that no record is shown
      // twice; where there is none, a page that says it is the end of the list
      const down = (L.dir || 1) > 0, nxt = down ? at : at - 1;
      if (L.total && at >= 0 && nxt >= 0 && nxt < L.total) selectIndex(nxt);
      else if (L.total && at >= 0) showEnd(down ? L.total : 0);
      else if (dlg.open) dlg.close();
    }
  }
  // The pop-up has run off the end of the list (the last record in the direction of travel was deleted). The gap is where that record was:
  // the arrows then go to its neighbour on the side that is left, and nothing is skipped.
  async function showEnd(gap, text) {
    const S = L.scope;
    const sel = S ? L.sel : null;
    await select(0);
    if (S) { L.sel = sel; S.k = gap; S.gap = true; }
    L.end = true; L.gone = true; L.anchor = S ? -1 : gap;
    $("rec-text").textContent = text || "End of list"; $("rec-text").classList.add("endlist"); L.textKey = null;
    updateNav();
  }
  // Undo: the server keeps every deletion and every edit of a record (30 days) on one stack; this takes back the last one
  // what Undo would do: the last action (a deletion or an edit of a record), with the date of the message it concerns
  function undoTip(u) {
    const when = NX.stamp(u.rx).slice(0, 16) + " UTC";
    if (u.kind === "edit") return `Undo ${u.desc} on message ${u.hex} (${when})`;
    if (u.kind === "cut") return `Undo the cut of message ${u.hex} (${when}): its two parts go and it comes back whole`;
    return u.count > 1 ? `Bring back the ${u.count} deleted records, the first is message ${u.hex} (${when}), in their old places` : `Bring back deleted message ${u.hex} (${when}) in its old place`;
  }
  function showUndo(u) {
    const b = $("n-undo"), ok = !!(u && u.available);
    b.classList.toggle("ghost", !admin()); b.disabled = !ok || !admin();
    $("ld-undo").disabled = !ok || !admin();
    $("ld-undo").title = ok ? undoTip(u) + "\nKey: Ctrl-Z" : "Nothing to undo";
    b.title = ok ? undoTip(u) + "\nKey: Ctrl-Z" : "Nothing to undo";
  }
  const loadUndo = () => { if (admin()) api("GET", "/api/messages/undo").then(showUndo).catch(() => {}); };
  // the record(s) come back as they were (old numbers and places); the first one is shown (selected) again
  async function undoDelete() {
    try {
      const r = await api("POST", "/api/messages/undo"); showUndo(r.undo);
      L.gen++; L.cache.clear(); L.chunks.clear();
      const j = await fetchRange(0, 1); L.total = j.total; L.all = j.all; L.lt = j.total; L.la = j.all;
      const ids = r.ids || [], p = params(); p.set("order", $("n-order").value); p.set("id", ids[0]);
      const at = ids.length ? (await api("GET", "/api/messages/locate?" + p)).index : -1;
      L.gone = false;
      const S = L.scope, back = S ? ids.filter((id) => S.removed.has(id) || (r.kind === "cut" && !S.items.some((x) => x.id === id))) : [];
      if (S && (r.removed || []).length) { const gone = new Set(r.removed); S.items = S.items.filter((x) => !gone.has(x.id)); }
      if (S && back.length) { // the records come back into the selection that is being read
        for (const id of back) S.removed.delete(id);
        S.items = await scopeItems(new Set([...S.items.map((x) => x.id), ...back]));
        S.k = Math.max(0, S.items.findIndex((x) => x.id === ids[0])); S.gap = false; L.end = false;
      }
      if (at >= 0) {
        L.anchor = at; L.sel = new Set(ids); L.selId = ids[0];
        scrollToIndex(at); render();
        if (S && back.length) L.sel = new Set(S.items.map((x) => x.id));
        await select(ids[0], true);
        $("n-selinfo").textContent = r.kind === "cut" ? "cut undone: the record is whole again" : r.kind === "edit" ? "edit undone" : `${r.restored} record${r.restored > 1 ? "s" : ""} restored`;
      } else {
        render(); indicate();
        $("n-selinfo").textContent = (r.kind === "edit" ? "edit undone" : `${r.restored} record${r.restored > 1 ? "s" : ""} restored`) + " (not in the current filter)";
      }
      indicate();
    } catch (e) { alert(e.message); loadUndo(); }
  }
  $("n-undo").onclick = undoDelete;
  $("ld-undo").onclick = undoDelete;
  // ---- Database dialog (administrators): compact, export, import ----
  const ddlg = $("db-dlg"), dmsg = (t) => { $("db-msg").textContent = t; };
  const fmtB = (n) => (n < 1024 ? n + " B" : n < 1048576 ? (n / 1024).toFixed(1) + " kB" : (n / 1048576).toFixed(1) + " MB");
  async function dbInfo() {
    try {
      const j = await api("GET", "/api/database");
      $("db-info").textContent = `${j.records} records, database ${fmtB(j.bytes)}. ${j.backups.length} backup${j.backups.length === 1 ? "" : "s"} in the backups folder of the data folder.`;
    } catch (e) { $("db-info").textContent = e.message; }
  }
  // ---- the trash (in the same dialog): bring back any deleted messages, in any order ----
  const tr = { sel: new Set(), seq: 0, timer: 0, ids: [] };
  async function trashLoad() {
    const seq = ++tr.seq, q = $("tr-q").value.trim();
    try {
      const j = await api("GET", "/api/trash?limit=200" + (q ? "&text=" + encodeURIComponent(q) : ""));
      if (seq !== tr.seq) return; // a newer search is on its way
      const list = $("tr-list"); list.textContent = "";
      tr.ids = j.records.map((r) => r.id);
      for (const id of [...tr.sel]) if (!tr.ids.includes(id) && !q) tr.sel.delete(id); // (what is gone from the trash)
      if (!j.records.length) list.append(el("div", { class: "trempty" }, q ? "No deleted message contains that text." : "The trash is empty."));
      for (const r of j.records) {
        const cb = el("input", { type: "checkbox" }); cb.checked = tr.sel.has(r.id);
        cb.onchange = () => { if (cb.checked) tr.sel.add(r.id); else tr.sel.delete(r.id); trashButtons(); };
        const row = el("label", { class: "trrow" }, cb,
          el("span", { class: "tr1" }, `${r.hex} \u00b7 ${NX.stamp(r.rx)} \u00b7 ${r.ch} kHz \u00b7 ${r.kind} \u00b7 ${r.st}`),
          el("span", { class: "tr2" }, `deleted ${NX.stamp(r.deleted)} \u00b7 ${r.text}`));
        list.append(row);
      }
      $("tr-info").textContent = `${j.total} message${j.total === 1 ? "" : "s"} in the trash` + (q ? " match" + (j.total === 1 ? "es" : "") : "") +
        (j.total > j.records.length ? `; the latest ${j.records.length} are shown (search to narrow the list)` : "") + ".";
      trashButtons();
    } catch (e) { $("tr-info").textContent = e.message; }
  }
  function trashButtons() {
    const n = tr.sel.size;
    $("tr-restore").disabled = n === 0;
    $("tr-restore").textContent = n ? `Restore ${n}` : "Restore";
    $("tr-all").textContent = tr.ids.length && tr.ids.every((id) => tr.sel.has(id)) ? "select none" : "select all";
  }
  $("tr-q").oninput = () => { clearTimeout(tr.timer); tr.timer = setTimeout(trashLoad, 300); };
  $("tr-all").onclick = () => {
    const all = tr.ids.length && tr.ids.every((id) => tr.sel.has(id));
    for (const id of tr.ids) if (all) tr.sel.delete(id); else tr.sel.add(id);
    for (const cb of $("tr-list").querySelectorAll("input")) cb.checked = !all;
    trashButtons();
  };
  $("tr-restore").onclick = async () => {
    const ids = [...tr.sel]; if (!ids.length) return;
    try {
      const r = await api("POST", "/api/trash/restore", { ids });
      tr.sel.clear(); showUndo(r.undo);
      dmsg(`${r.restored} message${r.restored === 1 ? "" : "s"} restored to the log.`);
      await trashLoad(); dbInfo(); await reload(); indicate();
    } catch (e) { dmsg(e.message); trashLoad(); }
  };
  $("n-db").onclick = () => {
    tr.sel.clear(); $("tr-q").value = ""; trashLoad();
    dmsg(""); dbInfo();
    const sum = filterOn() ? summaryText() : "";
    $("db-ex-f").disabled = !sum; $("db-ex-sum").textContent = sum ? "(" + sum + ")" : "(no filter is applied)";
    if (!sum) document.querySelector('input[name="db-ex"][value="all"]').checked = true;
    ddlg.showModal();
    prCount(); riCount(); rcCount();
  };
  $("db-close").onclick = () => ddlg.close();
  $("db-compact").onclick = async () => {
    try { const r = await api("POST", "/api/maintenance/compact"); dmsg(`Compacted: ${fmtB(r.before)} \u2192 ${fmtB(r.after)}. Backup: ${r.backup}`); dbInfo(); } catch (e) { dmsg(e.message); }
  };
  // ---- Identify again: give the messages without a station another try after keywords were added ----
  let riSeq = 0, riN = 0;
  const riBody = (dry) => ({ freq: Number($("ri-freq").value), reload: $("ri-reload").checked, dry });
  const riText = (r) => {
    const m = Object.entries(r.methods || {}).map(([k, v]) => `${v} by ${k}`).join(", ");
    const top = (r.top || []).slice(0, 8).map((t) => `${t.station} ${t.n}`).join("; ");
    return `${r.found} of ${r.checked} unidentified messages would get a station` + (r.found ? ` (${m}). Mostly: ${top}.` : ".");
  };
  const reloadText = (r) => {
    if (!r || !r.changed) return "";
    const bits = [`${r.stations} stations`];
    if (r.added) bits.push(`${r.added} added`);
    if (r.removed) bits.push(`${r.removed} removed`);
    return `Station file read again (${bits.join(", ")}). ` + (r.unresolved ? `${r.unresolved} messages belong to a station that is no longer in it. ` : "") + (r.warnings || []).join(" ") + " ";
  };
  async function riCount() {
    const seq = ++riSeq;
    $("ri-go").disabled = true; riN = 0;
    $("ri-count").textContent = "Checking\u2026";
    try {
      const j = await api("POST", "/api/maintenance/reident", riBody(true));
      if (seq !== riSeq) return;
      riN = j.result.found;
      $("ri-count").textContent = reloadText(j.reloaded) + riText(j.result);
      $("ri-go").disabled = !riN;
    } catch (e) { if (seq === riSeq) $("ri-count").textContent = e.message; }
  }
  $("ri-freq").onchange = riCount; $("ri-reload").onchange = riCount;
  $("ri-go").onclick = async () => {
    if (!riN || !confirm(`Give a station to ${riN} unidentified messages?\n\nA copy of the database is saved in the backups folder first, and Undo takes the whole change back.`)) return;
    $("ri-go").disabled = true;
    try {
      const j = await api("POST", "/api/maintenance/reident", riBody(false));
      dmsg(`${j.result.found} of ${j.result.checked} unidentified messages now have a station (Undo takes it back). Backup: ${j.backup}`);
      trashLoad(); dbInfo(); await reload(); indicate();
    } catch (e) { dmsg(e.message); }
    riCount();
  };
  // ---- Read the Chinese messages (486 kHz) again with the reader as it is now ----
  let rcN = 0;
  async function rcCount() {
    $("rc-go").disabled = true; rcN = 0;
    $("rc-count").textContent = "Checking\u2026";
    try {
      const r = (await api("POST", "/api/maintenance/reread-chinese", { dry: true })).result;
      rcN = r.changed;
      $("rc-count").textContent = r.checked ? `${r.changed} of ${r.checked} messages on 486 kHz would change` + (r.serials ? ` (${r.serials} header numbers get their digits).` : ".") : "There are no messages on 486 kHz.";
      $("rc-go").disabled = !rcN;
    } catch (e) { $("rc-count").textContent = e.message; }
  }
  $("rc-go").onclick = async () => {
    if (!rcN || !confirm(`Read ${rcN} messages on 486 kHz again?\n\nA copy of the database is saved in the backups folder first, and Undo takes the whole change back.`)) return;
    $("rc-go").disabled = true;
    try {
      const j = await api("POST", "/api/maintenance/reread-chinese", { dry: false });
      dmsg(`${j.result.changed} of ${j.result.checked} messages on 486 kHz were read again (Undo takes it back). Backup: ${j.backup}`);
      trashLoad(); dbInfo(); await reload(); indicate();
    } catch (e) { dmsg(e.message); }
    rcCount();
  };
  // ---- Prune: delete by date and / or distance, as YaND's log maintenance does ----
  const prBody = () => ({ mode: document.querySelector('input[name="pr-mode"]:checked').value, before: $("pr-date").value, km: Number($("pr-km").value), freq: Number($("pr-freq").value), erase: $("pr-erase").checked, compact: $("pr-compact").checked });
  const prWhat = (b) => ({ date: `received before ${b.before} (UTC)`, distance: `from stations closer than ${b.km} km`, both: `received before ${b.before} (UTC) and from stations closer than ${b.km} km`, unid: "without a station" })[b.mode] + (b.freq ? `, on ${b.freq} kHz` : "");
  let prSeq = 0, prN = 0;
  async function prCount() {
    const seq = ++prSeq, b = prBody();
    $("pr-go").disabled = true; prN = 0;
    if ((b.mode === "date" || b.mode === "both") && !b.before) { $("pr-count").textContent = "Choose the date."; return; }
    if ((b.mode === "distance" || b.mode === "both") && !(b.km > 0)) { $("pr-count").textContent = "Give the distance in km."; return; }
    try {
      const j = await api("POST", "/api/maintenance/prune", { ...b, dry: true });
      if (seq !== prSeq) return;
      prN = j.matches;
      $("pr-count").textContent = `${j.matches} of ${j.records} messages match: ${prWhat(b)}.`;
      $("pr-go").disabled = !j.matches;
    } catch (e) { if (seq === prSeq) $("pr-count").textContent = e.message; }
  }
  for (const id of ["pr-date", "pr-km", "pr-freq"]) $(id).oninput = prCount;
  for (const r of document.querySelectorAll('input[name="pr-mode"]')) r.onchange = prCount;
  $("pr-erase").onchange = () => { if ($("pr-erase").checked) $("pr-compact").checked = true; };
  $("pr-go").onclick = async () => {
    const b = prBody();
    if (!prN || !confirm(`Delete ${prN} messages ${prWhat(b)}?\n\n` + (b.erase ? "They are deleted for good: Undo cannot bring them back. A copy of the database is saved in the backups folder first." : "Undo (or the Trash) brings them back for 30 days. A copy of the database is saved in the backups folder first."))) return;
    $("pr-go").disabled = true;
    try {
      const j = await api("POST", "/api/maintenance/prune", b);
      dmsg(`${j.deleted} messages deleted` + (b.erase ? " for good" : " (Undo brings them back)") + (j.size_after !== undefined ? `; database ${fmtB(j.size_before)} \u2192 ${fmtB(j.size_after)}` : "") + (j.backup ? `. Backup: ${j.backup}` : "."));
      trashLoad(); dbInfo(); await reload(); indicate();
    } catch (e) { dmsg(e.message); }
    prCount();
  };
  $("db-export").onclick = () => {
    const filt = document.querySelector('input[name="db-ex"]:checked').value === "filter";
    const q = filt ? params() : new URLSearchParams();
    const a = document.createElement("a"); a.href = "/api/database/export" + (q.toString() ? "?" + q : ""); a.click();
    dmsg(filt ? "Exporting the filtered records\u2026" : "Exporting all records\u2026");
  };
  $("db-import").onclick = () => $("db-file").click(); // the button opens the file chooser; choosing a file continues below
  $("db-file").onchange = async () => {
    const f = $("db-file").files[0]; $("db-file").value = "";
    if (!f) return;
    const mode = document.querySelector('input[name="db-im"]:checked').value;
    if (mode === "replace" && !confirm(`Replace the whole log by the records in ${f.name}?\nThe current log is saved to the backups folder first.`)) return;
    dmsg("Importing\u2026");
    try {
      const r = await fetch("/api/database/import?mode=" + mode, { method: "POST", headers: { "X-Navtex": "1", "Content-Type": "application/octet-stream" }, body: f, credentials: "same-origin" });
      const j = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(j.error || r.statusText);
      const from = j.source ? ` from a ${j.source}` : "", nt = j.no_text ? ` ${j.no_text} of them have no text: it is not in the YaND database any more.` : "";
      dmsg((mode === "replace" ? `Replaced: ${j.added} records imported${from} (${j.replaced} were in the log; saved as ${j.backup}).` : `Merged: ${j.added} records added${from}, ${j.skipped} were already there.`) + nt);
      dbInfo(); loadUndo(); await reload(); indicate();
    } catch (e) { dmsg("Not imported: " + e.message); }
  };
  const showDbBtn = () => { $("n-db").classList.toggle("ghost", !admin()); $("n-undo").classList.toggle("ghost", !admin()); };
  $("n-delete").onclick = () => deleteSelected(false);
  $("ld-delete").onclick = () => deleteSelected(true); // no question asked: UNDO is next to it

  // ---- cutting a record in two (SERVER_DESIGN 63): two transmissions that ran together ----
  // The dialog shows the received lines (as they are stored: the operator's revisions and the autocorrection are not
  // applied, so that a position is a position in the received text) with a cut mark that a click or the arrow keys place.
  const cut = { rec: null, line: -1, col: 0 };
  const cutChars = (i) => Array.from(cut.rec.lines[i].x);
  // where navtexd would cut: before a ZCZC that is not at the start, or after the longest run of lines (two or more) with
  // almost no signal that is followed by a line with signal again
  function cutSuggest(lines) {
    for (let i = 1; i < lines.length; i++) if (/^\s*ZCZC/.test(lines[i].x)) return [i, 0];
    let best = null;
    for (let i = 1; i < lines.length; i++) {
      if (!(lines[i].q < 5)) continue;
      let j = i; while (j + 1 < lines.length && lines[j + 1].q < 5) j++;
      if (j - i >= 1 && j + 1 < lines.length && lines[j + 1].q >= 10 && (!best || j - i > best[1] - best[0])) best = [i, j];
      i = j;
    }
    return best ? [best[1] + 1, 0] : null;
  }
  const cutAt = (i, c) => new Date(Date.parse(cut.rec.lines[i].t) + c * 70);
  function cutPaint() {
    const box = $("cut-text"), r = cut.rec;
    box.replaceChildren();
    r.lines.forEach((l, i) => {
      const row = el("div", { class: "cl" + (cut.line >= 0 && (i > cut.line || (i === cut.line && cut.col === 0)) ? " two" : "") });
      row.dataset.i = i;
      const ct = el("span", { class: "ct" });
      if (i === cut.line) { const ch = cutChars(i); ct.append(ch.slice(0, cut.col).join(""), el("span", { class: "cutmark" }), ch.slice(cut.col).join("")); }
      else ct.append(l.x);
      row.append(el("span", { class: "cg", text: NX.stamp(Date.parse(l.t)).slice(11, 19) + "  " + String(Math.round(l.q)).padStart(3) + "%" }), ct);
      box.append(row);
    });
    const ok = cut.line >= 0 && !(cut.line === 0 && cut.col === 0);
    $("cut-ok").disabled = !ok;
    const p = $("cut-prev");
    if (cut.line < 0) { p.textContent = "Click in the text to place the cut."; return; }
    const before = [], after = [];
    r.lines.forEach((l, i) => { const ch = Array.from(l.x); if (i < cut.line) before.push(l.x); else if (i > cut.line) after.push(l.x); else { before.push(ch.slice(0, cut.col).join("")); after.push(ch.slice(cut.col).join("")); } });
    const last = before.map((x) => x.trim()).filter(Boolean).pop(), first = after.map((x) => x.trim()).filter(Boolean)[0];
    if (!last || !first) { p.textContent = !last ? "There is no text before the cut." : "There is no text after the cut."; $("cut-ok").disabled = true; return; }
    const t = NX.stamp(cutAt(cut.line, cut.col).getTime()).slice(11, 22);
    p.textContent = `Part 1 ends \u201c\u2026${last.slice(-40)}\u201d \u2014 part 2 begins \u201c${first.slice(0, 40)}\u2026\u201d at ${t} UTC` + (/^ZCZC/.test(first) ? " (with its own header)" : " (a fragment: no header)") + ".";
    box.querySelector(".cutmark")?.scrollIntoView({ block: "nearest" });
  }
  $("cut-text").addEventListener("click", (e) => {
    const pos = document.caretPositionFromPoint ? document.caretPositionFromPoint(e.clientX, e.clientY) : null;
    const rng = pos ? null : document.caretRangeFromPoint ? document.caretRangeFromPoint(e.clientX, e.clientY) : null;
    const node = pos ? pos.offsetNode : rng ? rng.startContainer : null, off = pos ? pos.offset : rng ? rng.startOffset : 0;
    const row = (node && (node.nodeType === 3 ? node.parentElement : node))?.closest(".cl");
    if (!row) return;
    const i = Number(row.dataset.i), ct = row.querySelector(".ct");
    let col;
    if (!ct.contains(node)) col = node && node.closest && node.closest(".cg") ? 0 : Array.from(cut.rec.lines[i].x).length;
    else { // characters before the click in this line's text (the mark splits it in two text nodes)
      const rg = document.createRange(); rg.setStart(ct, 0);
      try { rg.setEnd(node, off); } catch (x) { return; }
      col = Array.from(rg.toString()).length;
    }
    cut.line = i; cut.col = col; cutPaint();
  });
  $("cut-text").addEventListener("keydown", (e) => {
    if (cut.line < 0) { if (/^Arrow/.test(e.key)) { cut.line = 0; cut.col = 0; cutPaint(); e.preventDefault(); } return; }
    const n = cut.rec.lines.length, len = (i) => cutChars(i).length;
    if (e.key === "ArrowLeft") { if (cut.col > 0) cut.col--; else if (cut.line > 0) { cut.line--; cut.col = len(cut.line); } }
    else if (e.key === "ArrowRight") { if (cut.col < len(cut.line)) cut.col++; else if (cut.line < n - 1) { cut.line++; cut.col = 0; } }
    else if (e.key === "ArrowUp" && cut.line > 0) { cut.line--; cut.col = Math.min(cut.col, len(cut.line)); }
    else if (e.key === "ArrowDown" && cut.line < n - 1) { cut.line++; cut.col = Math.min(cut.col, len(cut.line)); }
    else if (e.key === "Home") cut.col = 0;
    else if (e.key === "End") cut.col = len(cut.line);
    else if (e.key === "Enter" && !$("cut-ok").disabled) { $("cut-ok").click(); }
    else return;
    e.preventDefault(); cutPaint();
  });
  $("ld-cut").onclick = () => {
    if (!admin() || !L.rec) return;
    cut.rec = L.rec;
    const sug = cutSuggest(L.rec.lines);
    [cut.line, cut.col] = sug || [-1, 0];
    $("cut-title").textContent = `Cut message ${NX.hex(L.rec.id)} (${NX.stamp(Date.parse(L.rec.rx)).slice(0, 16)} UTC, ${L.rec.st}) in two`;
    cutPaint();
    if (sug) $("cut-prev").textContent = "Suggested cut (where the signal comes back after a fade, or at a ZCZC). " + $("cut-prev").textContent;
    $("cut-dlg").showModal(); $("cut-text").focus();
  };
  $("cut-cancel").onclick = () => $("cut-dlg").close();
  $("cut-ok").onclick = async () => {
    const r = cut.rec;
    $("cut-ok").disabled = true;
    let res;
    try { res = await api("POST", `/api/messages/${r.id}/cut`, { v: r.v, line: cut.line, col: cut.col }); }
    catch (e) { alert(e.message); $("cut-ok").disabled = false; return; }
    $("cut-dlg").close();
    showUndo(res.undo);
    const ids = res.ids;
    L.gen++; L.cache.clear(); L.chunks.clear();
    try { const j = await fetchRange(0, 1); L.total = j.total; L.all = j.all; L.lt = j.total; L.la = j.all; } catch (e) { return; }
    const S = L.scope;
    if (S) { // reading a selection: the parts take the record's place in it
      S.items = await scopeItems(new Set([...S.items.map((x) => x.id).filter((id) => id !== r.id), ...ids]));
      S.k = Math.max(0, S.items.findIndex((x) => x.id === ids[0])); S.gap = false; L.end = false;
    }
    const p = params(); p.set("order", $("n-order").value); p.set("id", ids[0]);
    const at = (await api("GET", "/api/messages/locate?" + p)).index;
    if (at >= 0) { L.anchor = at; L.sel = S ? new Set(S.items.map((x) => x.id)) : new Set([ids[0]]); L.selId = ids[0]; scrollToIndex(at); render(); await select(ids[0], true); }
    else { render(); }
    $("n-selinfo").textContent = `cut in two: ${NX.hex(ids[0])} and ${NX.hex(ids[1])}` + (at < 0 ? " (not in the current filter)" : "") + ((res.notes || []).length ? " \u2014 " + res.notes.join("; ") : "");
    if (rvActive()) $("rec-title").textContent += "  \u2014 part 1 of the cut; part 2 is " + NX.hex(ids[1]);
    indicate();
  };
  $("ld-copy").onclick = (e) => copyPlain($("ld-copy"), e.shiftKey);
  $("ld-report").onclick = () => { if (L.selId) addToReport([L.selId]); };

  // ---- the report list ----
  let reportNote = 0;
  function addToReport(list) {
    if (!list.length) return;
    const n = NX.replist.add(list);
    const msg = n < 0 ? "not added: the report text has your edits (revert it first)" : n === list.length ? `${n} added to your report` : n ? `${n} added to your report (the rest were already there)` : "already in your report";
    $("n-selinfo").textContent = msg;
    if (rvActive()) $("rec-title").textContent += "  \u2014 " + (n < 0 ? "not added: the report text has your edits" : n ? "added to your report" : "already in your report");
    clearTimeout(reportNote); reportNote = setTimeout(render, 2500);
  }
  $("n-report").onclick = () => addToReport([...L.sel]);

  // ---- shift reverser: reverse a stretch of the message and, if it reads right, put it into the message ----
  // revSrc says where the text in the reverser came from: {l, s, e} (a suggestion) or {l, find, occ} (a selection)
  let revSrc = null;
  // (the server counts bytes, and the pound sign is two of them)
  const byteSlice = (x, a, b) => new TextDecoder().decode(new TextEncoder().encode(x).slice(a, b));
  function setRevSource(src) { revSrc = src; updateApply(); }
  // With a selection over several lines the reversed text must have the same lines as the selection: one replacement per line.
  const outLines = () => (revSrc && revSrc.parts ? $("rev-out").value.split("\n").map((x) => x.trim()) : null);
  function updateApply() {
    let ok = admin() && L.rec && revSrc && $("rev-out").value.trim() !== "", why = "";
    const ol = outLines();
    if (ok && ol && (ol.length !== revSrc.parts.length || ol.some((x) => x === ""))) { ok = false; why = ` The selection has ${revSrc.parts.length} line${revSrc.parts.length > 1 ? "s" : ""}: the text to put in must have the same number of lines, none empty.`; }
    // the server accepts printable ASCII and the pound sign (NAVTEX has it; the reverser makes it of an H), without < and >
    const odd = ($("rev-out").value.match(/[^\x20-\x7e\n£]|[<>]/) || [])[0];
    if (ok && odd) { ok = false; why = ` The text to put in has a character that cannot be put into a message: ${odd === "\r" ? "a line end" : `"${odd}"`}. Only printable ASCII characters and the pound sign, without < and >, are allowed.`; }
    $("rev-apply").disabled = !ok;
    $("rev-clear").disabled = !(revSrc || $("rev-out").value || String(window.getSelection()));
    $("rev-apply").title = ok ? "Put this text into the message in place of the selected text. The received text is kept (undo is possible)." : "Select text in the message; its reversal appears in the box. Correct it if needed, then use this." + why;
  }
  $("rev-out").addEventListener("input", updateApply);
  $("rev-clear").onclick = () => { window.getSelection().removeAllRanges(); revClear(); };
  $("rev-apply").addEventListener("mousedown", (e) => e.preventDefault()); // (a click must not clear the selection in the message)
  // The message text inside a selection, one part per line: the time stamps, the quality numbers and the line ends that the
  // selection also holds are left out. Each part says its line, its text and which occurrence of the text in the line it is.
  function selectedParts(sel) {
    const box = $("rec-text");
    if (!sel.rangeCount || !box.contains(sel.getRangeAt(0).commonAncestorContainer)) return [];
    const r = sel.getRangeAt(0), parts = [];
    box.querySelectorAll(".ln").forEach((ln) => {
      if (!r.intersectsNode(ln)) return;
      const tx = ln.querySelector(".tx"), rr = document.createRange();
      rr.selectNodeContents(tx);
      if (r.compareBoundaryPoints(Range.START_TO_START, rr) > 0) rr.setStart(r.startContainer, r.startOffset);
      if (r.compareBoundaryPoints(Range.END_TO_END, rr) < 0) rr.setEnd(r.endContainer, r.endOffset);
      const t = rr.toString();
      if (t.trim() === "") return;
      const pre = document.createRange();
      pre.selectNodeContents(tx); pre.setEnd(rr.startContainer, rr.startOffset);
      const before = pre.toString();
      let occ = 0; // the ones before the selection (the server counts them without overlap)
      for (let i = before.indexOf(t); i >= 0 && i + t.length <= before.length; i = before.indexOf(t, i + t.length)) occ++;
      parts.push({ l: Number(ln.dataset.i), text: t, occ });
    });
    return parts;
  }
  // The selected message text is reversed at once, into the one box (which can be corrected before Accept)
  let revSeq = 0;
  function revClear() { revSeq++; revSrc = null; $("rev-out").value = ""; updateApply(); }
  document.addEventListener("selectionchange", () => {
    if (!rvActive() || !L.rec || document.activeElement === $("rev-out")) return; // (editing the box must not lose what it came from)
    const sel = window.getSelection(), parts = String(sel) ? selectedParts(sel) : [];
    if (!parts.length) { if (revSrc || $("rev-out").value) revClear(); return; }
    const mine = ++revSeq, text = parts.map((p) => p.text).join("\n");
    clearTimeout(revTimer);
    revTimer = setTimeout(async () => {
      try {
        const out = (await api("POST", "/api/reverse", { text })).text;
        if (mine !== revSeq) return;
        revSrc = { parts }; $("rev-out").value = out;
      } catch (e) { if (mine !== revSeq) return; revSrc = null; $("rev-out").value = e.message; }
      updateApply();
    }, 120);
  });
  let revTimer = 0;
  $("rev-apply").onclick = async () => {
    if (!revSrc || !L.rec) return;
    if (revSrc.parts) {
      const ol = outLines();
      if (ol.length !== revSrc.parts.length) return;
      const keep = (re, x) => (x.match(re) || [""])[0]; // blanks at the ends of the selected part stay
      const revs = revSrc.parts.map((p, i) => ({ op: "add", l: p.l, find: p.text, occ: p.occ, t: keep(/^\s*/, p.text) + ol[i] + keep(/\s*$/, p.text) }));
      await patch(revs.length === 1 ? { rev: revs[0] } : { revs });
    } else {
      await patch({ rev: { op: "add", l: revSrc.l, s: revSrc.s, e: revSrc.e, t: $("rev-out").value.trim() } });
    }
    revClear();
  };

  // ---- live updates ----
  NX.listen("record", (r) => {
    if (r && (r.action === "delete" || r.action === "restore" || r.action === "update")) loadUndo();
    clearTimeout(L.timer);
    if (NX.shown("log") || (L.loaded && rvActive())) { L.timer = setTimeout(refresh, 400); return; } // (the Review may follow the newest)
    if (L.loaded && filterOn()) L.timer = setTimeout(liveCounts, 1000); // keep the "new hidden" count and the tab dot current
  });
  async function liveCounts() {
    try { const j = await fetchRange(0, 1); L.lt = j.total; L.la = j.all; indicate(); } catch (e) { /* ignore */ }
  }
  NX.listen("role", () => { showDbBtn(); loadUndo(); if (L.loaded) { render(); if (L.rec) showRecord(); } updateApply(); });
  NX.tabs.log = () => {
    applyPane(); showDbBtn(); loadUndo();
    if (!L.loaded) { L.loaded = true; reload(); return; }
    if (L.top > 0 && sc.scrollTop === 0 && sc.clientHeight > 0) { sc.scrollTop = L.top; render(); } // back from another tab: the view as it was
    refresh();
  };
})();
