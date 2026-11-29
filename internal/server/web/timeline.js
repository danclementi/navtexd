"use strict";
// Timeline tab: nine rows, one for each 10-minute transmission slot, the oldest at the top. Past slots list the stations that were
// decoded in them ("Portsmouth (x5)"), the current and later ones the stations of the priority list that are scheduled to start in
// them ("Den Helder (55°)": the bearing from the receiver). The rows from eight slots ago to eight ahead are loaded; dragging the
// contents (or the wheel, or the arrow keys) moves the window over them: dragged up fully it shows now and the next eight slots,
// dragged down fully the last eight and now. The priority list is the "Pri" column of the Stations tab.
(() => {
  const NX = window.NX, $ = NX.$, el = NX.el, api = NX.api;
  const SHOWN = 9;          // rows on the screen
  const HOME = 4;           // where the window rests at first: four slots back, now, four ahead
  const T = { data: null, h: 40, busy: false, snap: 0 };
  const view = () => $("tl-view");

  const hhmm = (ms) => { const d = new Date(ms); return NX.pad(d.getUTCHours()) + ":" + NX.pad(d.getUTCMinutes()); };

  function entries(list, past) {
    const out = [];
    list.forEach((e, i) => {
      if (i) out.push(", ");
      const brg = !past && e.brg != null ? ` (${e.brg}°)` : "";
      out.push(el("span", { class: past ? "tl-got" : "tl-due", text: e.name + (past ? ` (x${e.n})` : brg) }));
    });
    return out;
  }

  function rowEl(r, i, span) {
    const cls = i < span ? "past" : i === span ? "now" : "future";
    const row = el("div", { class: "tl-row " + cls, "data-i": String(i) });
    row.style.height = T.h + "px";
    const label = el("div", { class: "tl-t", title: new Date(r.t).toUTCString() }, el("b", { text: hhmm(r.t) }), el("small", { text: i === span ? "now" : (i - span > 0 ? "+" : "−") + Math.abs(i - span) * 10 + " min" }));
    const body = el("div", { class: "tl-body" });
    // the decoded stations and the stations due are paragraphs of their own, so that the current row (which has both) reads well;
    // each station stays in one piece, the line breaks come between them
    const para = (cls, head, list, past) => body.append(el("div", { class: "tl-p " + cls }, ...(head ? [el("span", { class: "tl-sep", text: head })] : []), ...entries(list, past)));
    if (i <= span && r.got.length) para("got", "", r.got, true);
    if (i >= span && r.due.length) para("due", i === span ? "due: " : "", r.due, false);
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
    $("tl-note").textContent = d.priority ? `${d.priority} station${d.priority > 1 ? "s" : ""} on the priority list` : "no stations on the priority list (tick Pri in the Stations tab)";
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

  const max = () => (T.data ? T.data.span : 8) * T.h;
  function goTo(row, smooth) {
    const v = view(), span = T.data ? T.data.span : 8;
    const to = Math.max(0, Math.min(span, row)) * T.h;
    v.scrollTo({ top: to, behavior: smooth ? "smooth" : "instant" });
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
      if (first) goTo(HOME, false);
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
      else if (e.key === "End") goTo(99, true);
      else return;
      e.preventDefault();
    });
  })();

  $("tl-now").onclick = () => goTo(HOME, true);
  $("tl-past").onclick = () => goTo(0, true);
  $("tl-next").onclick = () => goTo(99, true);
  window.addEventListener("resize", () => { if (!$("tab-timeline").hidden) fit(); });
  NX.listen("stations", () => { if (!$("tab-timeline").hidden) load(); }); // (a station put on or taken off the priority list)
  NX.tabs.timeline = () => { load(); requestAnimationFrame(fit); };
  setInterval(() => { if (!$("tab-timeline").hidden) load(); }, 15000);
})();
