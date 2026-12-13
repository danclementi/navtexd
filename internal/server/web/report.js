"use strict";
// Report tab: the records this user added from the Log tab (the list is kept in this browser, see replist.js), in time order (by frequency, decoding channel and time).
(() => {
  const NX = window.NX, $ = NX.$, el = NX.el, api = NX.api;
  const R = { rows: [], sel: new Set(), anchor: -1, edited: null, shown: 0 }; // edited: { text, key } while the report text has been edited by hand (key: the list and choices the generated text was made for)
  const admin = () => NX.state.role === "admin";

  function render() {
    const tb = document.querySelector("#rp-table tbody");
    tb.replaceChildren(...R.rows.flatMap((r, i) => {
      const tr = el("tr", { "data-id": r.id, class: R.sel.has(r.id) ? "sel" : "" });
      const p = R.rows[i - 1], gap = p && p.ch === r.ch && (p.rcv | 0) !== (r.rcv | 0); // a blank row between the decoding channels of one frequency
      tr.append(el("td", { text: NX.stamp(r.rx) }), el("td", { text: r.ch }), el("td", { text: r.q.toFixed(0) }), el("td", { text: (r.b1 || "?") + r.b2 + (r.ser || "") }),
        el("td", { text: r.st + (r.cmt ? ` [${r.cmt}]` : "") }), el("td", { class: "km", text: r.km ? r.km.toFixed(0) : "" }), el("td", { text: r.kind }));
      return gap ? [el("tr", { class: "rp-gap", "aria-hidden": "true" }, el("td", { colspan: 7 })), tr] : [tr];
    }));
    $("rp-count").textContent = `${R.rows.length} record${R.rows.length === 1 ? "" : "s"}`;
    $("rp-remove").disabled = !R.sel.size;
    $("rp-clear").disabled = !R.rows.length;
    $("rp-save").disabled = $("rp-copy").disabled = $("rp-edit").disabled = !R.rows.length;
    $("rp-edited").hidden = !R.edited;
    $("rp-info").hidden = !admin(); // personal information is only known to administrators
  }
  // ---- the text pane under the list and the splitter that sets its height (kept in this browser; like the Log tab's) ----
  const PH = "nx-report-pane";
  const pane = { h: 240, shown: true };
  try { const v = JSON.parse(localStorage.getItem(PH) || "null"); if (v && v.h >= 60) pane.h = v.h; if (v && v.shown === false) pane.shown = false; } catch (e) { /* default */ }
  function applyPane() {
    const tab = $("tab-report"), shown = pane.shown;
    const max = Math.max(80, (tab.clientHeight || 600) - 200);
    pane.h = Math.max(60, Math.min(max, pane.h));
    $("rppane").hidden = !shown;
    $("rppane").style.setProperty("--rp-h", pane.h + "px");
    $("rpsplit").setAttribute("aria-valuenow", shown ? String(Math.round(pane.h)) : "0");
    try { localStorage.setItem(PH, JSON.stringify({ h: Math.round(pane.h), shown })); } catch (e) { /* private mode */ }
  }
  {
    const sp = $("rpsplit");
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
    applyPane();
  }

  async function load() {
    let res;
    try { res = await api("POST", "/api/report/list", { ids: NX.replist.ids() }); R.rows = res.records; } catch (e) { $("rp-count").textContent = e.message; return; }
    showOrder(res.order);
    const have = new Set(R.rows.map((r) => r.id));
    NX.replist.keepOnly(R.rows.map((r) => r.id)); // records deleted from the log drop out of the list
    R.sel = new Set([...R.sel].filter((id) => have.has(id))); R.anchor = -1;
    if (R.shown && !have.has(R.shown)) showNone(); // the record in the text pane left the list
    render();
  }
  // the order of the report (report.sort), and where it is set
  function showOrder(order) {
    const p = $("rp-order"); p.replaceChildren();
    if (!order) return;
    p.append("Sorted by " + order + ".");
    if (admin()) {
      if (!R.orderMenu) R.orderMenu = NX.reportOrderMenu(() => load());
      else R.orderMenu.refresh();
      const a = document.createElement("button"); a.type = "button"; a.className = "linkbtn"; a.textContent = "Edit under Options \u203a Display";
      a.onclick = () => NX.openOptions("display");
      p.append(R.orderMenu, " ", a);
    } else p.append("(set by the administrator under Options \u203a Display)");
  }
  function showNone() { R.shown = 0; $("rp-title").textContent = ""; $("rp-text").textContent = ""; }
  async function show(id) {
    R.shown = id;
    try {
      const r = await api("GET", "/api/messages/" + id);
      if (R.shown !== id) return; // the pane has moved on (or been emptied) meanwhile
      $("rp-title").textContent = `${r.st} (${NX.hex(r.id)})`;
      $("rp-text").textContent = r.lines.map((l) => l.x).join("\n");
    } catch (e) { $("rp-text").textContent = e.message; }
  }
  // selection works as in the Log tab: click selects one record, Ctrl-click adds or removes one, Shift-click selects everything between the
  // last clicked record (the anchor) and this one, Ctrl-A selects all
  const rowIdx = (id) => R.rows.findIndex((r) => r.id === id);
  document.querySelector("#rp-table tbody").addEventListener("click", (e) => {
    const tr = e.target.closest("tr[data-id]");
    if (!tr) return;
    const id = Number(tr.dataset.id), i = rowIdx(id);
    if (e.ctrlKey || e.metaKey) { if (R.sel.has(id)) R.sel.delete(id); else R.sel.add(id); R.anchor = i; }
    else if (e.shiftKey && R.anchor >= 0 && R.anchor < R.rows.length) {
      window.getSelection().removeAllRanges();
      const a = Math.min(R.anchor, i), b = Math.max(R.anchor, i);
      R.sel = new Set(R.rows.slice(a, b + 1).map((r) => r.id)); // (the anchor stays where it was)
    } else { R.sel = new Set([id]); R.anchor = i; }
    render(); show(id);
  });
  document.addEventListener("keydown", (e) => {
    if (!(e.ctrlKey || e.metaKey) || e.altKey || e.key.toLowerCase() !== "a" || NX.state.tab !== "report" || document.querySelector("dialog[open]")) return;
    if (/INPUT|SELECT|TEXTAREA/.test(document.activeElement.tagName)) return;
    e.preventDefault(); R.sel = new Set(R.rows.map((r) => r.id)); render();
  });
  // The report text follows the list until it is edited by hand. While it is edited, a change of the list (or of the choices that make the
  // text) asks first: the edit belongs to the text as it was generated for one list. NX.replist asks through guard.
  const clearEdits = () => { R.edited = null; genKey = null; }; // (genKey: the generated text is made again when it is next shown)
  const dropEdits = () => {
    if (!R.edited) return true;
    if (!confirm("The report text has your edits, and changing the report discards them.\n\nOK = discard the edits and go on.\nCancel = leave everything as it is.")) return false;
    clearEdits(); render(); return true;
  };
  NX.replist.guard = dropEdits;
  $("rp-remove").onclick = async () => { if (NX.replist.remove([...R.sel]) === false) return; R.sel = new Set(); R.anchor = -1; await load(); };
  $("rp-clear").onclick = async () => {
    if (!confirm("Remove all records from the report list? (The records stay in the log.)")) return;
    if (NX.replist.clear() === false) return;
    R.sel = new Set(); await load();
  };
  // ---- the report as text: save (with the browser's save dialog where it has one) or copy ----
  const infoMode = () => (admin() ? (document.querySelector("input[name=rp-info]:checked") || {}).value || "omit" : "omit");
  try { const m = localStorage.getItem("nx-rp-info"); const r = m && document.querySelector(`input[name=rp-info][value=${m}]`); if (r) r.checked = true; } catch (e) { /* no storage */ }
  let lastInfo = infoMode();
  document.querySelectorAll("input[name=rp-info]").forEach((r) => {
    r.onchange = () => {
      if (!dropEdits()) { document.querySelector(`input[name=rp-info][value=${lastInfo}]`).checked = true; return; } // keep the edited text and the old choice
      lastInfo = r.value; render(); textChanged();
      try { localStorage.setItem("nx-rp-info", r.value); } catch (e) { /* no storage */ }
    };
  });
  // "include comments": the comment of each record goes at the end of its line in the report (kept in this browser; on by default)
  const commentsOn = () => $("rp-comments").checked;
  try { if (localStorage.getItem("nx-rp-comments") === "0") $("rp-comments").checked = false; } catch (e) { /* no storage */ }
  $("rp-comments").onchange = () => {
    if (!dropEdits()) { $("rp-comments").checked = !$("rp-comments").checked; return; } // keep the edited text and the old choice
    render(); textChanged();
    try { localStorage.setItem("nx-rp-comments", commentsOn() ? "1" : "0"); } catch (e) { /* no storage */ }
  };
  const key = () => NX.replist.ids().join(",") + "|" + infoMode() + "|" + (commentsOn() ? "c" : "");
  // a short message, shown in the Report tab and in the Report text tab
  const note = (t) => { $("rp-msg").textContent = $("re-msg").textContent = t; clearTimeout(note.t); note.t = setTimeout(() => { $("rp-msg").textContent = $("re-msg").textContent = ""; }, 4000); };
  const crlf = (t) => t.replace(/\r?\n/g, "\r\n");
  const generated = async () => {
    const r = await fetch("/api/report/text", { method: "POST", credentials: "same-origin", headers: { "X-Navtex": "1", "Content-Type": "application/json" }, body: JSON.stringify({ ids: NX.replist.ids(), info: infoMode(), comments: commentsOn() }) });
    if (!r.ok) throw new Error(r.statusText);
    return r.text();
  };
  const reportText = async () => (R.edited ? crlf(R.edited.text) : generated());
  // saves text (with the browser's save dialog where it has one); true if it was saved
  async function saveText(text) {
    const d = new Date(), z = (n) => String(n).padStart(2, "0");
    const name = `NDX${d.getFullYear()}${z(d.getMonth() + 1)}${z(d.getDate())}_${z(d.getHours())}${z(d.getMinutes())}${z(d.getSeconds())}.TXT`;
    try {
      if (window.showSaveFilePicker) {
        const h = await window.showSaveFilePicker({ suggestedName: name, types: [{ description: "Text file", accept: { "text/plain": [".txt", ".TXT"] } }] });
        const w = await h.createWritable(); await w.write(text); await w.close();
        note("Saved " + h.name);
      } else {
        // no save dialog in this browser: an ordinary download (the browser may ask where to put it)
        const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
        const a = el("a", { href: url, download: name }); document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(url), 5000);
        note("Downloaded " + name);
      }
      return true;
    } catch (e) { if (e.name !== "AbortError") note("Not saved: " + e.message); return false; }
  }
  async function copyText(t) {
    try {
      if (navigator.clipboard && window.isSecureContext) await navigator.clipboard.writeText(t);
      else { const ta = el("textarea", { style: "position:fixed;opacity:0" }); ta.value = t; document.body.append(ta); ta.select(); const ok = document.execCommand("copy"); ta.remove(); if (!ok) throw new Error("the browser refused"); }
      note("Copied to the clipboard.");
      return true;
    } catch (e) { note("Not copied: " + e.message); return false; }
  }
  $("rp-save").onclick = async () => { try { await saveText(await reportText()); } catch (e) { note("Not saved: " + e.message); } };
  $("rp-copy").onclick = async () => { try { await copyText(await reportText()); } catch (e) { note("Not copied: " + e.message); } };
  $("rp-unedit").onclick = () => { clearEdits(); render(); textChanged(); note("Edits discarded."); };

  // ---- the report text: in the Report text tab or, where that tab is not on screen, in a pop-up that holds the same editor ----
  // The text is made from the list as it is now, and follows it until you edit it. The edit lives in this browser only, never in the log
  // records. In the pop-up, cancel puts back what was there when it opened; accept keeps it.
  const ta = $("re-text"), body = $("re-body"), tabSec = $("tab-retext"), dlg = $("rp-dlg");
  let gen = "", genKey = null, gseq = 0, tt = 0, snap = null, snapText = "";
  ta.readOnly = true; // until the first text has been made
  const stale = () => !!R.edited && R.edited.key !== key(); // records were deleted from the log: the edited text does not follow the list
  const counts = () => {
    const t = ta.value;
    $("re-count").textContent = `${t ? t.split("\n").length : 0} lines, ${t.length} characters${R.edited ? " \u2014 edited" : ""}${stale() ? " \u2014 the list has changed, revert to follow it" : ""}`;
    $("re-revert").disabled = !R.edited;
    $("re-copy").disabled = $("re-save").disabled = !NX.replist.count();
  };
  const setText = (t) => { const y = ta.scrollTop, x = ta.scrollLeft; ta.value = t; ta.scrollTop = y; ta.scrollLeft = x; counts(); };
  async function refresh() {
    const my = ++gseq, k = key();
    let text = "";
    try { if (NX.replist.count()) text = (await generated()).replace(/\r\n/g, "\n"); } catch (e) { note("Cannot make the report: " + e.message); return; }
    if (my !== gseq || R.edited) return; // a newer request, or edits made while this one was running
    gen = text; genKey = k; ta.readOnly = false; setText(gen);
  }
  const showing = () => NX.shown("retext") || dlg.open;
  function textChanged() { // the list or a choice changed: an unedited text is made again, an edited one stays
    counts();
    if (!showing()) return;
    clearTimeout(tt); tt = setTimeout(() => { if (!R.edited) refresh(); else counts(); }, 80);
  }
  ta.addEventListener("input", () => {
    if (ta.value === gen) R.edited = null; else if (R.edited) R.edited.text = ta.value; else R.edited = { text: ta.value, key: genKey };
    counts(); render();
  });
  $("re-revert").onclick = async () => {
    if (R.edited && !confirm("Replace the text with the report as generated from the list?\n\nYour edits are lost.")) return;
    clearEdits(); render(); await refresh(); note("Reverted.");
  };
  $("re-save").onclick = () => $("rp-save").onclick();
  $("re-copy").onclick = () => $("rp-copy").onclick();
  async function openDialog() {
    if (!R.edited && genKey !== key()) await refresh();
    snap = R.edited ? { ...R.edited } : null; snapText = ta.value;
    $("re-host").append(body); counts();
    dlg.showModal(); ta.focus({ preventScroll: true }); ta.setSelectionRange(0, 0); ta.scrollTop = 0;
  }
  $("rp-edit").onclick = () => {
    if (NX.shown("retext")) { ta.focus(); return; } // the tab is on screen: the text is edited there
    openDialog().catch((e) => note("Cannot edit: " + e.message));
  };
  dlg.addEventListener("close", () => { tabSec.append(body); counts(); render(); });
  const cancelDialog = () => {
    if (ta.value !== snapText && !confirm("Discard your changes to the report text?")) return;
    R.edited = snap; if (!snap) genKey = null; ta.value = snapText; counts(); render(); dlg.close();
  };
  $("re-accept").onclick = () => dlg.close();
  $("re-cancel").onclick = $("re-close").onclick = cancelDialog;
  dlg.addEventListener("cancel", (e) => { e.preventDefault(); cancelDialog(); });
  NX.tabs.retext = () => { counts(); if (!R.edited && genKey !== key()) refresh(); };

  NX.listen("role", () => { render(); textChanged(); });
  // in a tiled layout the Report (and its text) can be on screen while records are added in the Log tile
  let rlt = 0;
  NX.listen("replist", () => { if (NX.shown("report")) { clearTimeout(rlt); rlt = setTimeout(load, 80); } textChanged(); });
  NX.tabs.report = load;
  // Options > Display: report.sort as a list of selects, one level per line: the key, and what separates its groups.
  // The hidden input inp holds the setting's text (frequency:heading,channel:blank,time:none); a change is saved at once.
  NX.reportSortUI = (inp) => {
    const KEYS = [["", "\u2014"], ["frequency", "Frequency"], ["navarea", "NAVAREA"], ["b1", "B1"], ["time", "Date/Time"], ["channel", "Channel"], ["station", "Station"], ["comment", "Comment"]];
    const SEPS = [["heading", "column heading"], ["blank", "blank line"], ["none", "nothing"]];
    const LEVELS = KEYS.length - 1;
    const box = document.createElement("div"); box.className = "rpsort";
    const menu = NX.reportOrderMenu((sort) => { inp.value = inp.dataset.orig = sort; load(sort); });
    const top = document.createElement("div"); top.append(menu); box.append(top);
    const rows = [];
    for (let i = 0; i < LEVELS; i++) {
      const line = document.createElement("div");
      const k = document.createElement("select"), sp = document.createElement("select");
      for (const [v, t] of KEYS) k.add(new Option(t, v));
      for (const [v, t] of SEPS) sp.add(new Option(t, v));
      k.title = i === 0 ? "Sort first by" : "Then by (among records that are level so far)";
      sp.title = "What goes between the groups of this level: the column heading again, a blank line, or nothing";
      const lab = document.createElement("span"); lab.textContent = i === 0 ? "Sort by" : "then by";
      const lab2 = document.createElement("span"); lab2.textContent = "between groups:";
      line.append(lab, k, lab2, sp); box.append(line); rows.push({ k, sp, lab2 });
      k.onchange = sp.onchange = () => { sync(); save(); };
    }
    const note = document.createElement("p"); note.className = "small";
    note.textContent = "Records that are still level after the last level are in time order. When a level changes, the levels after it start new groups too, so the strongest separator among them is used.";
    box.append(note);
    const sync = () => { // a key can be chosen once; a level without a key has no separator
      const used = new Set(rows.map((r) => r.k.value).filter(Boolean));
      for (const r of rows) {
        for (const o of r.k.options) o.disabled = !!o.value && o.value !== r.k.value && used.has(o.value);
        r.sp.disabled = !r.k.value; r.sp.hidden = r.lab2.hidden = !r.k.value;
      }
    };
    const load = (spec) => {
      spec = (spec || "").trim().toLowerCase();
      const parts = spec === "none" ? [] : (spec || "frequency:heading,channel:blank,time:none").split(",").filter(Boolean);
      rows.forEach((r, i) => { const [k, s] = (parts[i] || "").split(":"); r.k.value = k || ""; r.sp.value = s || "none"; });
      sync();
    };
    const save = () => {
      const parts = rows.filter((r) => r.k.value).map((r) => r.k.value + ":" + r.sp.value);
      inp.value = parts.length ? parts.join(",") : "none";
      inp.dispatchEvent(new Event("change"));
      setTimeout(() => load(inp.value), 0); // (a refused change puts the saved value back)
      setTimeout(() => menu.refresh(), 600); // (once the change is saved: the menu shows which named order it is)
    };
    load(inp.value);
    return box;
  };
  // The menu of named report orders (like the Layout menu): the built-in Standard order and the ones saved on the server.
  // Choosing one sets report.sort; "Save this order as..." names the order in use; onChanged(sort) follows a choice.
  NX.reportOrderMenu = (onChanged) => {
    const sel = document.createElement("select"); sel.className = "rporders";
    sel.title = "Named report orders: choose one to use it, or save the order in use under a name";
    let data = null;
    const key = (o, built) => (built ? "b:" : "s:") + o.name;
    const fill = () => {
      sel.replaceChildren();
      const add = (v, t, off) => { const o = new Option(t, v); o.disabled = !!off; sel.add(o); return o; };
      let cur = "";
      for (const o of data.builtin) { add(key(o, true), "Order: " + o.name); if (!cur && o.sort === data.current) cur = key(o, true); }
      for (const o of data.saved) { add(key(o, false), "Order: " + o.name); if (!cur && o.sort === data.current) cur = key(o, false); }
      if (!cur) { add("@custom", "Order: not saved"); cur = "@custom"; }
      add("", "\u2500\u2500\u2500\u2500\u2500\u2500\u2500\u2500", true);
      add("@save", "Save this order as\u2026");
      add("@del", "Delete a saved order\u2026", !data.saved.length);
      sel.value = cur; sel.dataset.cur = cur;
    };
    const refresh = async () => { try { data = await api("GET", "/api/report/orders"); fill(); } catch (e) { /* (an older server) */ } };
    const find = (v) => [...data.builtin.map((o) => [key(o, true), o]), ...data.saved.map((o) => [key(o, false), o])].find(([k]) => k === v);
    sel.onchange = async () => {
      const v = sel.value; sel.value = sel.dataset.cur; sel.blur();
      if (!data || v === "@custom" || v === sel.dataset.cur) return;
      try {
        if (v === "@save") {
          let n = prompt("Name for this report order (kept on the server, for every administrator):", "");
          if (n === null) return;
          n = n.trim().replace(/\s+/g, " ");
          if (!n) return;
          const old = data.saved.find((o) => o.name.toLowerCase() === n.toLowerCase());
          if (old && !confirm("Replace the saved order \u201c" + old.name + "\u201d?")) return;
          data = await api("PUT", "/api/report/orders", { name: n, sort: data.current }); fill(); return;
        }
        if (v === "@del") {
          const r = sel.getBoundingClientRect();
          NX.popup(r.left, r.bottom, data.saved.map((o) => ({ text: "Delete \u201c" + o.name + "\u201d", tip: o.sort, fn: async () => {
            if (!confirm("Delete the saved order \u201c" + o.name + "\u201d? The order in use does not change.")) return;
            try { data = await api("POST", "/api/report/orders/delete", { name: o.name }); fill(); } catch (e) { alert(e.message); }
          } })));
          return;
        }
        const hit = find(v); if (!hit) return;
        await api("PUT", "/api/settings", { changes: { "report.sort": hit[1].sort } });
        await refresh();
        if (onChanged) onChanged(hit[1].sort);
      } catch (e) { alert(e.message); }
    };
    sel.refresh = refresh;
    refresh();
    return sel;
  };
})();
