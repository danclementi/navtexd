"use strict";
// Message markers in received text, also when damaged: ZCZC (start), NNNN (end) and what they read as in the figures shift
// (+:+: and ,,,,). A stretch of four characters is a hit when at least three are the right one and the fourth is the right one,
// an unreadable mark (~ or *) or any other character, a blank too (a damaged letter can be received as the space code): ZCZC, ZC~C,
// 7CZC, ZCLC, ZC C. Two right characters are never a hit. Where hits overlap the one with fewer wrong characters wins, then the earlier one.
(() => {
  const PATTERNS = [
    { p: "ZCZC", note: "ZCZC, the start of a message" },
    { p: "NNNN", note: "NNNN, the end of a message" },
    { p: "+:+:", note: "ZCZC read in the figures shift" },
    { p: ",,,,", note: "NNNN read in the figures shift" },
  ];
  const FREE = "~*";

  function findMarkers(text) {
    const hits = [];
    for (const pat of PATTERNS) {
      for (let i = 0; i + 4 <= text.length; i++) {
        let real = 0, wrong = 0;
        for (let k = 0; k < 4; k++) {
          const c = text[i + k];
          if (c === pat.p[k]) real++;
          else if (FREE.includes(c)) continue;
          else wrong++;
        }
        if (real >= 3 && wrong <= 1) hits.push({ s: i, e: i + 4, p: pat.p, note: pat.note, wrong });
      }
    }
    hits.sort((a, b) => (a.wrong - b.wrong) || (a.s - b.s));
    const taken = new Array(text.length).fill(false), out = [];
    for (const h of hits) {
      let free = true;
      for (let k = h.s; k < h.e; k++) if (taken[k]) { free = false; break; }
      if (!free) continue;
      for (let k = h.s; k < h.e; k++) taken[k] = true;
      out.push(h);
    }
    return out.sort((a, b) => a.s - b.s);
  }

  if (typeof module !== "undefined" && module.exports) module.exports = { findMarkers };
  if (typeof window !== "undefined" && window.NX) window.NX.findMarkers = findMarkers;
})();
