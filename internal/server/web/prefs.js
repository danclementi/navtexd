"use strict";
// Display settings (layouts, column choices, colours, scope and schedule choices) are kept by each browser in localStorage.
// A browser that has none of its own (a new one, or one whose site data were cleared) starts from the defaults that the
// operator saved on the server (Options, "Defaults for new browsers"). This script runs before the others, so that they
// find the settings when they read them. The defaults fill in only what the browser does not have, and only once per
// browser: after that the browser's own settings rule.
(() => {
  const MARK = "nx-defaults";
  const SKIP = new Set(["nx-chan", "nx-advanced", "nx-report-ids", MARK]); // belong to one session or one person
  // the keys that may be defaults (the server applies the same rule)
  const ok = (k) => !SKIP.has(k) && !(k.startsWith("nx-log-") && k !== "nx-log-pane") && (k.startsWith("nx-") || k.startsWith("navtex."));
  window.NXPrefs = {
    ok,
    // the settings of this browser that can be defaults
    collect() {
      const o = {};
      try { for (let i = 0; i < localStorage.length; i++) { const k = localStorage.key(i); if (ok(k)) o[k] = localStorage.getItem(k); } } catch (e) { /* no storage */ }
      return o;
    },
  };
  try {
    if (localStorage.getItem(MARK)) return;
    const x = new XMLHttpRequest();
    x.open("GET", "/api/ui-defaults", false); // once, at the first visit: the page must not read its settings before they are here
    x.setRequestHeader("X-Navtex", "1");
    x.send();
    if (x.status !== 200) return; // not allowed yet (log in first) or no server: try again at the next load
    const p = JSON.parse(x.responseText).prefs || {};
    for (const [k, v] of Object.entries(p)) if (ok(k) && typeof v === "string" && localStorage.getItem(k) === null) localStorage.setItem(k, v);
    localStorage.setItem(MARK, "1");
  } catch (e) { /* no storage, or an old server */ }
})();
