"use strict";
// Colours of the message text: the ticker, the current text, the Log pane, the Review, the report text and its editor all
// draw the text in --msg-ink on --msg-bg. A browser picks a preset or its own pair (kept in localStorage; not tied to
// the page's light or dark mode). The marks in the text (keywords, ZCZC / NNNN, reversal candidates, inverted lines) get
// colours worked out from the pair, so that each stays distinct and readable on any background; autocorrected words are
// drawn in reverse video (the pair swapped) and need nothing.
(() => {
  const NX = window.NX, $ = NX.$, el = NX.el;
  const K_INK = "nx-msgcolor", K_BG = "nx-msgbg", K_SCHEME = "nx-msgscheme";

  // ---- colour arithmetic: sRGB hex <-> OKLCH, WCAG contrast ----
  const hex2rgb = (h) => { const n = parseInt(h.slice(1), 16); return [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((v) => v / 255); };
  const rgb2hex = (c) => "#" + c.map((v) => Math.round(Math.min(1, Math.max(0, v)) * 255).toString(16).padStart(2, "0")).join("");
  const lin = (v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
  const gam = (v) => (v <= 0.0031308 ? 12.92 * v : 1.055 * v ** (1 / 2.4) - 0.055);
  function toOklch(h) {
    const [r, g, b] = hex2rgb(h).map(lin);
    const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
    const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
    const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
    const L = 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s;
    const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
    const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
    return [L, Math.hypot(A, B), ((Math.atan2(B, A) * 180) / Math.PI + 360) % 360];
  }
  function fromOklch(L, C, H) { // linear sRGB, possibly out of gamut
    const a = C * Math.cos((H * Math.PI) / 180), b = C * Math.sin((H * Math.PI) / 180);
    const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
    const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
    const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
    return [4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s];
  }
  function oklch(L, C, H) { // the nearest colour in sRGB: chroma reduced until it fits
    for (let c = C; c >= 0; c -= 0.005) {
      const v = fromOklch(L, c, H);
      if (v.every((x) => x >= -0.0005 && x <= 1.0005)) return rgb2hex(v.map(gam));
    }
    return rgb2hex(fromOklch(L, 0, H).map(gam));
  }
  const lum = (h) => { const [r, g, b] = hex2rgb(h).map(lin); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
  const contrast = (a, b) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
  const mix = (a, b, t) => { const x = hex2rgb(a), y = hex2rgb(b); return rgb2hex(x.map((v, i) => v * t + y[i] * (1 - t))); };

  // the colours of the marks, from the pair: each mark has a hue of its own, turned from the text's hue (a grey text is
  // treated as green), at the text's lightness, so that it stands out from the background as much as the text does
  function derive(ink, bg) {
    const [L, C, H] = toOklch(ink), base = C > 0.04 ? H : 145, c = Math.min(0.17, Math.max(0.12, C));
    // at the text's lightness a dark text gives dull marks: move toward the middle, where colours are strongest, as far as
    // the mark still stands out from the background (5:1)
    const hue = (d) => {
      let best = oklch(L, c, (base + d) % 360);
      for (let l = L; Math.abs(l - 0.6) > 0.01; l += l < 0.6 ? 0.02 : -0.02) {
        const v = oklch(l, 0.17, (base + d) % 360);
        if (contrast(v, bg) < 5) break;
        best = v;
      }
      return best;
    };
    // a tinted box: as much of the mark's colour as keeps the text on it readable (4.5:1), between 15 and 40 %
    const tint = (col, most) => { let t = most; while (t > 0.15 && contrast(ink, mix(col, bg, t)) < 4.5) t -= 0.01; return mix(col, bg, t); };
    const zap = hue(250);
    return { cand: hue(150), inv: hue(60), kw: tint(hue(100), 0.4), zap, zapbg: tint(zap, 0.3) };
  }

  // the text colour turned round the HSL colour wheel (how reversal candidates were coloured before there were presets)
  function hslTurn(h, deg) {
    const [r, g, b] = hex2rgb(h), mx = Math.max(r, g, b), mn = Math.min(r, g, b), l = (mx + mn) / 2, d = mx - mn;
    if (!d) return h;
    const s = d / (1 - Math.abs(2 * l - 1));
    let H = mx === r ? ((g - b) / d) % 6 : mx === g ? (b - r) / d + 2 : (r - g) / d + 4;
    H = (H * 60 + deg + 360) % 360;
    const c = (1 - Math.abs(2 * l - 1)) * s, x = c * (1 - Math.abs(((H / 60) % 2) - 1)), m = l - c / 2;
    const [r1, g1, b1] = H < 60 ? [c, x, 0] : H < 120 ? [x, c, 0] : H < 180 ? [0, c, x] : H < 240 ? [0, x, c] : H < 300 ? [x, 0, c] : [c, 0, x];
    return rgb2hex([r1 + m, g1 + m, b1 + m]);
  }

  // the presets; Teletype keeps the look navtexd always had, marks included
  const TT = { ink: "#8cf0a0", bg: "#0f1722" };
  const PRESETS = [
    { id: "teletype", name: "Teletype", ...TT, marks: { cand: hslTurn(TT.ink, 150), kw: mix("#e8c020", TT.bg, 0.55), zap: "#2fb36a", zapbg: mix("#2fb36a", TT.bg, 0.62), inv: "#e8b040" } },
    { id: "amber", name: "Amber", ink: "#ffb84d", bg: "#16110a" },
    { id: "blue", name: "Night blue", ink: "#dbe6f5", bg: "#14213d" },
    { id: "paper", name: "Paper", ink: "#2b2a26", bg: "#f5efdf" },
    { id: "daylight", name: "Daylight", ink: "#111111", bg: "#ffffff" },
  ];
  const DEF = PRESETS[0];

  let cur = { id: DEF.id, ink: DEF.ink, bg: DEF.bg };
  const valid = (h) => typeof h === "string" && /^#[0-9a-f]{6}$/i.test(h);
  function load() {
    try {
      const id = localStorage.getItem(K_SCHEME), ink = localStorage.getItem(K_INK), bg = localStorage.getItem(K_BG);
      const p = PRESETS.find((x) => x.id === id);
      if (p) return { id: p.id, ink: p.ink, bg: p.bg };
      if (valid(ink) || valid(bg)) return { id: "custom", ink: valid(ink) ? ink : DEF.ink, bg: valid(bg) ? bg : DEF.bg }; // (also a colour picked before there were presets)
    } catch (e) { /* no storage */ }
    return { id: DEF.id, ink: DEF.ink, bg: DEF.bg };
  }
  function save() {
    try {
      if (cur.id === DEF.id) { localStorage.removeItem(K_SCHEME); localStorage.removeItem(K_INK); localStorage.removeItem(K_BG); return; }
      localStorage.setItem(K_SCHEME, cur.id); localStorage.setItem(K_INK, cur.ink); localStorage.setItem(K_BG, cur.bg);
    } catch (e) { /* no storage */ }
  }
  function marksOf(s) {
    const p = PRESETS.find((x) => x.id === s.id);
    const d = derive(s.ink, s.bg);
    if (p && p.marks) Object.assign(d, p.marks);
    return d;
  }
  const VARS = { cand: "--msg-cand", inv: "--msg-inv", kw: "--msg-kw", zap: "--msg-zap", zapbg: "--msg-zapbg" };
  function apply() {
    const st = document.documentElement.style, m = marksOf(cur);
    st.setProperty("--msg-ink", cur.ink);
    st.setProperty("--msg-bg", cur.bg);
    for (const [k, v] of Object.entries(VARS)) st.setProperty(v, m[k]);
    const b = $("msg-scheme");
    if (b) { b.style.setProperty("--sw-ink", cur.ink); b.style.setProperty("--sw-bg", cur.bg); }
    sync();
  }
  NX.msgColours = { derive, contrast, PRESETS, get: () => ({ ...cur, marks: marksOf(cur) }) };

  // ---- the panel: presets, the two pickers, the contrast, a sample with every kind of mark ----
  const btn = $("msg-scheme"), pan = $("msg-schemep"), ink = $("msg-color"), bg = $("msg-bgcolor");
  const presetBox = $("msg-presets"), cr = $("msg-contrast");
  for (const p of PRESETS) {
    const b = el("button", { type: "button", class: "msgpreset", "data-id": p.id, title: p.name },
      el("span", { class: "msgsw", text: "Aa" }), el("span", { text: p.name }));
    b.querySelector(".msgsw").style.cssText = `color:${p.ink};background:${p.bg}`;
    b.onclick = () => { cur = { id: p.id, ink: p.ink, bg: p.bg }; save(); apply(); };
    presetBox.append(b);
  }
  function sync() {
    ink.value = cur.ink; bg.value = cur.bg;
    for (const b of presetBox.children) b.classList.toggle("on", b.dataset.id === cur.id);
    const c = contrast(cur.ink, cur.bg), ok = c >= 4.5;
    cr.textContent = `contrast ${c.toFixed(1)}:1` + (ok ? "" : ": hard to read");
    cr.classList.toggle("bad", !ok);
    cr.title = "How far apart the text and background colours are (WCAG contrast ratio). Below 4.5:1 the text is hard to read for many people.";
    $("msg-custom").classList.toggle("on", cur.id === "custom");
  }
  const picked = () => { cur = { id: "custom", ink: ink.value, bg: bg.value }; save(); apply(); };
  ink.oninput = bg.oninput = picked;
  $("msg-reset").onclick = () => { cur = { id: DEF.id, ink: DEF.ink, bg: DEF.bg }; save(); apply(); };
  const show = (on) => { if (on) NX.floatPanel(pan, btn, "right"); else pan.hidden = true; btn.setAttribute("aria-expanded", String(on)); };
  window.addEventListener("resize", () => { if (!pan.hidden) show(false); });
  document.addEventListener("scroll", (e) => { if (!pan.hidden && !pan.contains(e.target) && !NX.floatOpened(pan)) show(false); }, true);
  document.body.append(pan); // (drawn on the page itself, so that a tile cannot clip it) // (it would stay where the button was)
  btn.onclick = () => show(pan.hidden);
  document.addEventListener("pointerdown", (e) => { if (!pan.hidden && !pan.contains(e.target) && !btn.contains(e.target)) show(false); }, true);
  pan.addEventListener("keydown", (e) => { if (e.key === "Escape") { e.preventDefault(); show(false); btn.focus(); } });

  // ---- the font: the system's monospaced font (as before), DejaVu Sans Mono (built in), or a monospaced font found on
  // this computer. Kept per browser like the colours, applied to the same text areas (--msg-font).
  const K_FONT = "nx-msgfont", MONO = getComputedStyle(document.documentElement).getPropertyValue("--mono").trim() || "monospace";
  const DEJAVU = '"NX DejaVu Sans Mono", ' + MONO;
  const KNOWN = ["Bitstream Vera Sans Mono", "DejaVu Sans Mono", "Hack", "Menlo", "Consolas", "Cascadia Mono", "Cascadia Code", "Lucida Console",
    "Lucida Sans Typewriter", "Courier New", "Liberation Mono", "Noto Sans Mono", "Ubuntu Mono", "Source Code Pro", "Fira Mono", "Fira Code",
    "JetBrains Mono", "IBM Plex Mono", "Roboto Mono", "Inconsolata", "SF Mono", "Monaco", "Andale Mono", "PT Mono", "Droid Sans Mono", "Courier"];
  // a font is on this computer when text in it measures differently from the browser's own fallbacks
  function installed(name) {
    const c = document.createElement("canvas").getContext("2d"), s = "mmmmmmmmmmlli10OO@#WWwwiiii";
    return ["monospace", "serif", "sans-serif"].some((base) => {
      c.font = `72px ${base}`; const a = c.measureText(s).width;
      c.font = `72px "${name}", ${base}`; return c.measureText(s).width !== a;
    });
  }
  const fsel = $("msg-font");
  fsel.append(new Option("System monospace (default)", ""), new Option("DejaVu Sans Mono (built in)", "dejavu"));
  const found = KNOWN.filter((n) => { try { return installed(n); } catch (e) { return false; } });
  if (found.length) {
    const g = document.createElement("optgroup"); g.label = "On this computer";
    for (const n of found) g.append(new Option(n, "local:" + n));
    fsel.append(g);
  }
  const fontStack = (v) => (v === "dejavu" ? DEJAVU : v.startsWith("local:") ? `"${v.slice(6)}", ${MONO}` : MONO);
  function setFont(v, keep) {
    if (v.startsWith("local:") && ![...fsel.options].some((o) => o.value === v)) { // (stored here once, not on this computer now: add it anyway; the browser falls back)
      fsel.append(new Option(v.slice(6) + " (not found)", v));
    }
    fsel.value = v;
    document.documentElement.style.setProperty("--msg-font", fontStack(v));
    if (keep) try { if (v) localStorage.setItem(K_FONT, v); else localStorage.removeItem(K_FONT); } catch (e) { /* no storage */ }
  }
  fsel.onchange = () => setFont(fsel.value, true);
  let f0 = "";
  try { f0 = localStorage.getItem(K_FONT) || ""; } catch (e) { /* no storage */ }
  setFont(f0, false);
  NX.msgColours.fonts = () => found.slice();

  cur = load();
  apply();
})();
