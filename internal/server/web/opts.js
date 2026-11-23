"use strict";
// Extra parts of the Options tab: selective logging.
(() => {
  const NX = window.NX, $ = NX.$, el = NX.el;

  NX.optionsExtra = async (box) => {
    box.replaceChildren();
    if (NX.state.role !== "admin") return;
    let stations, logged;
    try {
      await NX.loadStations();
      stations = NX.stationList();
      const off = new Set((await NX.api("GET", "/api/logging")).disabled);
      logged = new Set(stations.filter((s) => !off.has(s.id)).map((s) => s.id));
    } catch (e) { return; }
    const grid = el("div", { class: "sellog" });
    const freq = el("select", {}, new Option("all frequencies", ""), new Option("518", "518"), new Option("490", "490"), new Option("486", "486"), new Option("424", "424"));
    const msg = el("span", { class: "small" });
    const visible = () => stations.filter((s) => !freq.value || String(s.freq) === freq.value);
    const count = () => { msg.textContent = `${stations.length - logged.size} of ${stations.length} stations are not logged`; };
    function render() {
      grid.replaceChildren();
      for (const s of visible()) {
        const cb = el("input", { type: "checkbox", checked: logged.has(s.id) });
        cb.onchange = () => { if (cb.checked) logged.add(s.id); else logged.delete(s.id); count(); };
        grid.append(el("label", { title: `NAVAREA ${s.area}` }, cb, `${s.freq} ${s.area}${s.b1} ${s.call} ${s.name},${s.cc}`));
      }
      count();
    }
    const all = el("button", { type: "button", text: "Check all" }), none = el("button", { type: "button", text: "Uncheck all" }), save = el("button", { type: "button", text: "Save selection" });
    all.onclick = () => { visible().forEach((s) => logged.add(s.id)); render(); };
    none.onclick = () => { visible().forEach((s) => logged.delete(s.id)); render(); };
    freq.onchange = render;
    save.onclick = async () => {
      try { await NX.api("PUT", "/api/logging", { disabled: stations.filter((s) => !logged.has(s.id)).map((s) => s.id) }); msg.textContent = "Saved."; }
      catch (e) { msg.textContent = "Not saved: " + e.message; }
    };
    const d = el("details", { open: true }, el("summary", { text: "Selective logging" }),
      el("p", { class: "small", text: "Messages from unchecked stations are identified but not stored. Use this to leave out strong local stations." }),
      el("div", { class: "row" }, freq, all, none, save, msg), grid);
    box.append(d);
    render();
  };
  // Defaults for new browsers: the display settings of this browser, offered to every browser that has none of its own.
  NX.optionsDefaults = (box) => {
    box.replaceChildren();
    if (NX.state.role !== "admin") return;
    const msg = el("span", { class: "small" });
    const save = el("button", { type: "button", text: "Use this browser's settings" }), clear = el("button", { type: "button", text: "Remove the defaults" });
    const send = async (prefs, done) => {
      try { const r = await NX.api("PUT", "/api/ui-defaults", { prefs }); msg.textContent = done(r.n); } catch (e) { msg.textContent = "Not saved: " + e.message; }
    };
    save.onclick = () => send(window.NXPrefs.collect(), (n) => `Saved ${n} settings as the defaults.`);
    clear.onclick = () => send({}, () => "The defaults are removed.");
    box.append(el("details", {}, el("summary", { text: "Defaults for new browsers" }),
      el("p", { class: "small", text: "Layouts, column choices, colours and the like are kept by each browser. A browser that has none of its own (a new one, or one whose site data were cleared) starts from the settings saved here, so the viewers see the layout you chose and a cleared browser comes back as it was. The choice of channel, the advanced switch and the Report list are not part of it." }),
      el("div", { class: "row" }, save, clear, msg)));
  };
})();
