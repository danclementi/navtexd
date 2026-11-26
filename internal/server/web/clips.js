// Audio clips: the "Save clip" button and the list in the Database tab.
(() => {
  const { $, el, api, state } = NX;
  const admin = () => state.role === "admin";
  const size = (b) => (b >= 1048576 ? (b / 1048576).toFixed(1) + " MB" : Math.round(b / 1024) + " kB");
  let busy = false;

  async function load() {
    const tb = document.querySelector("#clip-table tbody");
    if (!admin()) { $("clipbox").hidden = true; return; }
    $("clipbox").hidden = false;
    let j;
    try { j = await api("GET", "/api/clips"); } catch (e) { $("clip-msg").textContent = e.message; return; }
    tb.replaceChildren();
    j.clips.forEach((c) => {
      const del = el("button", { type: "button", class: "linkbtn", text: "delete", title: "Delete this clip" });
      del.onclick = async () => {
        if (!confirm("Delete " + c.name + "?")) return;
        try { await api("DELETE", "/api/clips/" + encodeURIComponent(c.name)); } catch (e) { $("clip-msg").textContent = e.message; }
        load();
      };
      const a = el("a", { href: "/api/clips/" + encodeURIComponent(c.name), download: c.name, text: (c.start ? NX.stamp(c.start).slice(0, 19) : c.name) + (c.input ? "  (ch " + c.input + ")" : ""), title: c.name });
      tb.append(el("tr", {}, [el("td", {}, [a]), el("td", { text: c.s ? Math.round(c.s) + " s" : "" }), el("td", { text: size(c.bytes) }), el("td", {}, [del])]));
    });
    $("clip-msg").textContent = j.clips.length ? "Folder: " + j.dir : "No clips yet. Folder: " + j.dir;
  }

  $("b-clip").onclick = async () => {
    if (busy) return;
    const b = $("b-clip"), lab = b.querySelector("span"), old = lab.textContent;
    let wait;
    try { wait = (await api("POST", "/api/clips" + (NX.state.sel ? "?ch=" + NX.state.sel : ""))).wait_s; } catch (e) { lab.textContent = "failed"; b.title = e.message; setTimeout(() => { lab.textContent = old; }, 3000); return; }
    busy = true; b.disabled = true;
    const end = Date.now() + wait * 1000;
    const tick = () => {
      const left = Math.ceil((end - Date.now()) / 1000);
      if (left > 0) { lab.textContent = left + " s"; setTimeout(tick, 250); return; }
      lab.textContent = "saved";
      setTimeout(() => { lab.textContent = old; b.disabled = !admin(); busy = false; load(); }, 2000);
    };
    tick();
  };
  // Recording of the signal after the down-converter: the button starts and stops it; the label shows the time recorded.
  const hms = (s) => { s = Math.max(0, Math.round(s)); const p = (n) => String(n).padStart(2, "0"); return Math.floor(s / 3600) + ":" + p(Math.floor(s / 60) % 60) + ":" + p(s % 60); };
  function showRec() {
    const b = $("b-rec"), lab = b.querySelector("span");
    const recs = (state.chans || []).map((c) => c && c.meters && c.meters.rec).filter(Boolean);
    const on = recs.filter((r) => r.on), err = recs.find((r) => r.err);
    b.classList.toggle("rec", on.length > 0);
    b.classList.toggle("on", false);
    if (on.length) {
      lab.textContent = "\u25CF " + hms(Math.max(...on.map((r) => r.s)));
      b.title = "Recording " + on.length + " channel" + (on.length > 1 ? "s" : "") + ": " + Math.round(on.reduce((a, r) => a + r.mb, 0)) + " MB written. Press to stop.";
    } else {
      lab.textContent = err ? "stopped" : "record";
      b.title = (err ? "Recording stopped: " + err.err + "\n" : "") + "Record the signal of every running live channel after the down-converter (about 115 MB per hour and channel). Folder and limits: Options, Recording.";
    }
    b.dataset.on = on.length ? "1" : "";
  }
  $("b-rec").onclick = async () => {
    const b = $("b-rec"), on = b.dataset.on === "1";
    try { await api("POST", "/api/record", { on: !on }); } catch (e) { b.title = e.message; $("b-rec").querySelector("span").textContent = "failed"; setTimeout(showRec, 3000); return; }
    setTimeout(showRec, 1500);
  };
  setInterval(showRec, 1000);
  document.querySelector("button[data-tab=database]").addEventListener("click", load);
})();
