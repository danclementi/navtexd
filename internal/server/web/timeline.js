"use strict";
// Timeline tab: nine rows, one for each 10-minute transmission slot, the oldest at the top. Past slots list the stations that were
// decoded in them ("Portsmouth (x5)"), the current and later ones the stations of the priority list that are scheduled to start in
// them ("Den Helder (55°)": the bearing from the receiver). The rows from eight slots ago to eight ahead are loaded; dragging the
// contents (or the wheel, or the arrow keys) moves the window over them: dragged up fully it shows now and the next eight slots,
// dragged down fully the last eight and now. The priority list is the "Pri" column of the Stations tab.
(() => {
  const NX = window.NX, $ = NX.$, el = NX.el, api = NX.api;
  const SHOWN = 9;          // rows on the screen
  const BEFORE = 4;         // where the window rests at first: four slots back, now, four ahead
  const T = { data: null, h: 40, busy: false, snap: 0 };
  const view = () => $("tl-view");

  // The filters: the decoding channels and the carrier frequencies that count (check boxes, as in the log filter, with ALL and CLEAR).
  // They act on what is drawn, past and future alike; the rows as loaded stay as they are, so a change shows at once. Kept in the
  // browser. Nothing checked shows nothing.
  const RCVS = [1, 2, 3, 4], FREQS = [518, 490, 486, 424, 4209.5];
  const LIST = { rcv: RCVS, freq: FREQS }, KEEP = "nx-tl-";
  const F = { rcv: new Set(RCVS), freq: new Set(FREQS) };
  for (const k of ["rcv", "freq"]) {
    try {
      const v = JSON.parse(localStorage.getItem(KEEP + k) || "null");
      if (Array.isArray(v)) F[k] = new Set(v.map(Number).filter((x) => LIST[k].includes(x)));
    } catch (e) { /* (no storage: the filters start as all) */ }
  }
  const filtered = () => F.rcv.size < RCVS.length || F.freq.size < FREQS.length;
  function initFilters() {
    for (const k of ["rcv", "freq"]) {
      const grp = $("tp-" + k), box = grp.querySelector(".pickboxes");
      const boxes = () => [...box.querySelectorAll("input")];
      for (const c of LIST[k]) {
        const l = el("label"), x = el("input", { type: "checkbox", value: String(c) });
        x.checked = F[k].has(c);
        l.append(x, ...(k === "freq" ? [el("span", { class: "tl-fq " + fqClass(c), text: "\u25CF" })] : []), String(c));
        box.append(l);
      }
      const read = () => {
        F[k] = new Set(boxes().filter((x) => x.checked).map((x) => Number(x.value)));
        grp.classList.toggle("empty", F[k].size === 0);
        try { localStorage.setItem(KEEP + k, JSON.stringify([...F[k]])); } catch (e) { /* (no storage) */ }
        render();
      };
      grp.classList.toggle("empty", F[k].size === 0);
      box.addEventListener("change", read);
      grp.querySelectorAll(".pickbtns button").forEach((b) => { b.onclick = () => { for (const x of boxes()) x.checked = b.dataset.all === "1"; read(); }; });
    }
  }
  // what a channel is tuned to, on the boxes of the Channel group
  function channelTitles() {
    for (const c of (T.data && T.data.channels) || []) {
      const x = $("tp-rcv").querySelector(`input[value="${c.ch}"]`);
      if (x) x.parentElement.title = `Channel ${c.ch}: ${c.khz} kHz` + (c.on ? "" : " (not running)");
    }
  }
  // the entries of a row that pass the filters. Decoded: the parts (channel, frequency) that pass are added up. Due: the
  // frequency passes, and, when channels are left out, one of the channels that are in is tuned to it.
  function gotOf(r) {
    const out = [];
    for (const e of r.got) {
      const n = e.src ? e.src.reduce((a, s) => a + (F.rcv.has(s.ch) && F.freq.has(s.f) ? s.n : 0), 0) : e.n;
      if (n > 0) out.push({ ...e, n });
    }
    return out.sort((a, b) => b.n - a.n || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  }
  function dueOf(r) {
    const tuned = new Set(((T.data && T.data.channels) || []).filter((c) => c.on && F.rcv.has(c.ch)).map((c) => c.khz));
    const byCh = F.rcv.size < RCVS.length;
    return r.due.filter((e) => F.freq.has(e.f) && (!byCh || tuned.has(e.f)));
  }

  // minutes from now: "+40 min", "−2 h 10"
  const rel = (m) => { const a = Math.abs(m), sg = m > 0 ? "+" : "\u2212"; return a < 60 ? `${sg}${a} min` : `${sg}${Math.floor(a / 60)} h` + (a % 60 ? ` ${NX.pad(a % 60)}` : ""); };
  const hhmm = (ms) => { const d = new Date(ms); return NX.pad(d.getUTCHours()) + ":" + NX.pad(d.getUTCMinutes()); };

  // The frequency of an entry: a station that is due has it; a decoded entry has it when all its parts were received on one
  // frequency (an unidentified entry may hold several). Shown as a dot in the colour of the Frequency check box.
  const freqOf = (e) => e.f || (e.src && e.src.length && e.src.every((x) => x.f === e.src[0].f) ? e.src[0].f : 0);
  const fqClass = (f) => "fq-" + Math.floor(f);
  // The path marks (internal/timeline/path.go): three bars, filled as the path is likely to be open.
  const BARS = { likely: "\u25B0\u25B0\u25B0", possible: "\u25B0\u25B0\u25B1", unlikely: "\u25B0\u25B1\u25B1" };
  const SAY = { likely: "likely", possible: "possible", unlikely: "unlikely" };
  const deg = (n) => (n < 0 ? "\u2212" + -n : String(n)) + "\u00B0";
  function pathTip(e, t) {
    const p = e.path;
    const why = p.ground ? (p.km <= 400 ? "within ground-wave range" : "near enough for the ground wave by day")
      : p.dark === 100 ? "the path is dark all the way" : `${p.dark} % of the path is dark`;
    return `${e.name}${e.f ? ` on ${e.f} kHz` : ""}: ${SAY[p.mark]} (${why})\n` +
      `${p.km} km. The sun at ${hhmm(t + 5 * 60000)} UTC: ${deg(p.sun_rx)} here, ${deg(p.sun_mid)} half way, ${deg(p.sun_tx)} at the station.\n` +
      "A rough guide from where it is dark along the path (the D layer absorbs medium-wave skywave by day); storms, static and the station's power are not in it.";
  }
  function entries(list, past, t) {
    const out = [];
    list.forEach((e, i) => {
      if (i) out.push(", ");
      const f = freqOf(e);
      const parts = [];
      if (f) parts.push(el("span", { class: "tl-fq " + fqClass(f), text: "\u25CF", title: f + " kHz" }));
      const brg = !past && e.brg != null ? ` (${e.brg}°)` : "";
      parts.push(e.name + (past ? ` (x${e.n})` : brg));
      const span = el("span", { class: past ? "tl-got" : "tl-due" }, ...parts);
      if (!past && e.path) {
        span.append(el("span", { class: "tl-pm pm-" + e.path.mark, text: BARS[e.path.mark] || "" }));
        span.title = pathTip(e, t);
      } else if (f) span.title = `${e.name}: ${f} kHz`;
      out.push(span);
    });
    return out;
  }

  function rowEl(r, i, span) {
    const cls = i < span ? "past" : i === span ? "now" : "future";
    const row = el("div", { class: "tl-row " + cls, "data-i": String(i) });
    row.style.height = T.h + "px";
    const label = el("div", { class: "tl-t", title: new Date(r.t).toUTCString() }, el("b", { text: hhmm(r.t) }),
      el("span", { class: "tl-l", text: r.letter || "", title: r.letter ? `Slot ${r.letter}: the stations with the ID letter ${r.letter} start in it (every four hours)` : "" }),
      el("small", { text: i === span ? "now" : rel((i - span) * 10) }));
    const body = el("div", { class: "tl-body" });
    // the decoded stations and the stations due are paragraphs of their own, so that the current row (which has both) reads well;
    // each station stays in one piece, the line breaks come between them
    const para = (cls, head, list, past) => body.append(el("div", { class: "tl-p " + cls }, ...(head ? [el("span", { class: "tl-sep", text: head })] : []), ...entries(list, past, r.t)));
    const got = i <= span ? gotOf(r) : [], due = i >= span ? dueOf(r) : [];
    if (got.length) para("got", "", got, true);
    if (due.length) para("due", i === span ? "due: " : "", due, false);
    if (!body.children.length) body.append(el("span", { class: "tl-none", text: "\u2014" }));
    body.title = body.textContent === "\u2014" ? "" : body.textContent;
    row.append(label, body);
    return row;
  }

  // a row whose text is longer than the room it has shows a mark at its bottom edge (the whole text is its tooltip)
  function marks() {
    for (const b of $("tl-rows").querySelectorAll(".tl-body")) b.classList.toggle("more", b.scrollHeight > b.clientHeight + 1);
  }

  function render() {
    const d = T.data, v = view();
    if (!d) return;
    const keep = v.scrollTop;
    $("tl-rows").replaceChildren(...d.rows.map((r, i) => rowEl(r, i, d.span)));
    v.scrollTop = keep;
    marks();
    channelTitles();
    $("tl-note").textContent = (d.priority ? `${d.priority} station${d.priority > 1 ? "s" : ""} on the priority list` : "no stations on the priority list (tick Pri in the Stations tab)") + (filtered() ? " · filters on" : "");
  }

  // the height of a row: the room of the tab divided by nine
  function fit() {
    const v = view();
    if (!v.clientHeight) return;
    const h = Math.max(24, v.clientHeight / SHOWN); // (not rounded: nine rows fill the room exactly, so that fully dragged up or down shows nine)
    if (Math.abs(h - T.h) < 0.01 && T.data) return;
    const at = v.scrollTop / T.h;
    T.h = h;
    v.style.setProperty("--tl-h", h + "px");
    for (const r of $("tl-rows").children) r.style.height = h + "px";
    v.scrollTop = at * h;
    marks();
  }

  // the rows run from twelve hours back to twelve hours ahead; the window of nine moves over them
  const lastTop = () => (T.data ? Math.max(0, T.data.rows.length - SHOWN) : 0);
  const home = () => (T.data ? Math.max(0, T.data.span - BEFORE) : 0);
  const max = () => lastTop() * T.h;
  const atRow = () => Math.round(view().scrollTop / T.h);
  function goTo(row, smooth) {
    const to = Math.max(0, Math.min(lastTop(), row)) * T.h;
    const far = Math.abs(to - view().scrollTop) > 2 * SHOWN * T.h; // (a long way, to an end or back to now: at once)
    view().scrollTo({ top: to, behavior: smooth && !far ? "smooth" : "instant" });
  }
  const settle = () => goTo(Math.round(view().scrollTop / T.h), true);

  async function load() {
    if (T.busy) return;
    T.busy = true;
    try {
      const first = !T.data;
      T.data = await api("GET", "/api/timeline");
      fit();
      render();
      if (first) goTo(home(), false);
    } catch (e) {
      $("tl-note").textContent = "Could not load the timeline: " + (e && e.message ? e.message : e);
    } finally { T.busy = false; }
  }

  // dragging the contents: the rows follow the pointer and settle on a whole row when it is let go
  (() => {
    const v = view();
    let y0 = 0, s0 = 0, id = null;
    v.addEventListener("pointerdown", (e) => {
      if (e.button !== 0 && e.pointerType === "mouse") return;
      id = e.pointerId; y0 = e.clientY; s0 = v.scrollTop;
      v.setPointerCapture(id);
      v.classList.add("drag");
    });
    v.addEventListener("pointermove", (e) => {
      if (id !== e.pointerId) return;
      v.scrollTop = Math.max(0, Math.min(max(), s0 - (e.clientY - y0)));
    });
    const end = (e) => {
      if (id !== e.pointerId) return;
      id = null;
      v.classList.remove("drag");
      settle();
    };
    v.addEventListener("pointerup", end);
    v.addEventListener("pointercancel", end);
    v.addEventListener("wheel", (e) => {
      e.preventDefault();
      v.scrollTop = Math.max(0, Math.min(max(), v.scrollTop + e.deltaY * (e.deltaMode === 1 ? T.h / 3 : 1)));
      clearTimeout(T.snap);
      T.snap = setTimeout(settle, 140);
    }, { passive: false });
    v.addEventListener("keydown", (e) => {
      const row = Math.round(v.scrollTop / T.h);
      if (e.key === "ArrowUp" || e.key === "PageUp") goTo(row - (e.key === "PageUp" ? 4 : 1), true);
      else if (e.key === "ArrowDown" || e.key === "PageDown") goTo(row + (e.key === "PageDown" ? 4 : 1), true);
      else if (e.key === "Home") goTo(0, true);
      else if (e.key === "End") goTo(lastTop(), true);
      else return;
      e.preventDefault();
    });
  })();

  initFilters();
  $("tl-now").onclick = () => goTo(home(), true);
  $("tl-past").onclick = () => goTo(atRow() - SHOWN, true);
  $("tl-next").onclick = () => goTo(atRow() + SHOWN, true);
  // the rows follow the height of the view, whatever changes it (the window, a tile, the filters wrapping onto more lines)
  if (window.ResizeObserver) new ResizeObserver(() => { if (!$("tab-timeline").hidden) fit(); }).observe(view());
  else window.addEventListener("resize", () => { if (!$("tab-timeline").hidden) fit(); });
  NX.listen("stations", () => { if (!$("tab-timeline").hidden) load(); }); // (a station put on or taken off the priority list)
  NX.tabs.timeline = () => { load(); requestAnimationFrame(fit); };
  setInterval(() => { if (!$("tab-timeline").hidden) load(); }, 15000);
})();
