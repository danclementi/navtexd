"use strict";
// Message markers in received text, also when damaged: ZCZC (start), NNNN (end) and what they read as in the figures shift
// (+:+: and ,,,,). A stretch of four characters is a hit when
//   strong: every character is the right one or an unreadable mark (~ or *) and at least three are the right one: ZCZC, ZC~C;
//   weak:   exactly three are the right one and the fourth is a different character: 7CZC, ZCLC.
// A window with a blank in it is not looked at. Where hits overlap the strong one wins, then the earlier one.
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
        let real = 0, wrong = 0, blank = false;
        for (let k = 0; k < 4; k++) {
          const c = text[i + k];
          if (c === pat.p[k]) real++;
          else if (FREE.includes(c)) continue;
          else if (/\s/.test(c)) { blank = true; break; }
          else wrong++;
        }
        if (blank || real < 3) continue;
        if (wrong === 0) hits.push({ s: i, e: i + 4, p: pat.p, note: pat.note, strong: true });
        else if (wrong === 1) hits.push({ s: i, e: i + 4, p: pat.p, note: pat.note, strong: false });
      }
    }
    hits.sort((a, b) => (b.strong - a.strong) || (a.s - b.s));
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
