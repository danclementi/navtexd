"use strict";
// The access tokens of AI assistants (MCP clients), on the Assistants page of the Options tab. A new token is shown once, in a
// box that is always there (so nothing on the page moves); the server keeps only its hash.
(() => {
  const NX = window.NX, el = NX.el;

  const day = (t) => (t ? NX.stamp(Date.parse(t)).slice(0, 16) + " UTC" : "");

  async function copy(text) {
    if (navigator.clipboard && window.isSecureContext) return navigator.clipboard.writeText(text);
    const ta = el("textarea", { style: "position:fixed;opacity:0" }); ta.value = text; document.body.append(ta); ta.select();
    const ok = document.execCommand("copy"); ta.remove();
    if (!ok) throw new Error("the browser refused");
  }

  let last = null; // the newest token made in this page (it stays shown when the Options tab is rebuilt, e.g. by Save changes)

  NX.assistants = async (box) => {
    box.replaceChildren();
    if (NX.state.role !== "admin") return;
    const msg = el("span", { class: "small aimsg" });
    const state = el("p", { class: "small aistate" });
    const addr = el("p", { class: "small" });
    const name = el("input", { type: "text", maxlength: "40", placeholder: "e.g. Claude Desktop", title: "Shown in the system log and on every change the token makes" });
    const scope = (v, tip) => { const cb = el("input", { type: "checkbox", value: v }); return [cb, el("label", { class: "check", title: tip }, cb, " " + v)]; };
    const [rd, rdl] = scope("read", "Search and read the log, stations, schedule and status; build reports. Every token can read.");
    // always on: shown as an ordinary ticked box (a disabled one is drawn so faintly that it looks empty), which a click does not change
    rd.checked = true; rd.setAttribute("aria-readonly", "true"); rd.onclick = (e) => e.preventDefault();
    const [wr, wrl] = scope("write", "Change records: station, B1 and NAVAREA, comment, reversed stretches (later versions)");
    const [stn, stnl] = scope("stations", "Change the station table: keywords (later versions)");
    const exp = el("select", { title: "When the token stops working" }, new Option("never expires", "0"), new Option("expires in 30 days", "30"), new Option("expires in 90 days", "90"), new Option("expires in a year", "365"));
    const make = el("button", { type: "button", text: "Make token" });
    const tokBox = el("input", { type: "text", readonly: true, class: "aitok", placeholder: "A new token is shown here, once." });
    const cp = el("button", { type: "button", text: "Copy", disabled: true });
    const table = el("table", { class: "aitab" });

    const render = (j) => {
      const on = j.enabled, tun = j.tunnel && j.tunnel_listen;
      state.textContent = !on ? "Assistants are switched off: /mcp does not answer. Switch on server.mcp_enabled above and save."
        : tun ? "Assistants can connect on the local network and through the tunnel, with one of the tokens below."
          : "Assistants can connect on the local network only, with one of the tokens below" + (j.tunnel_listen ? " (switch on server.mcp_tunnel for the internet)." : " (there is no tunnel listener for the internet).");
      addr.textContent = `Address to give the assistant: ${location.origin}/mcp` + (j.tunnel_listen ? "  \u00b7  through the tunnel: https://<your tunnel's host name>/mcp" : "");
      table.replaceChildren(el("tr", {}, ...["Name", "Scopes", "Made", "Last used", "Expires", ""].map((h) => el("th", { text: h }))));
      if (!j.tokens.length) table.append(el("tr", {}, el("td", { colspan: "6", class: "small", text: "No tokens yet." })));
      for (const t of j.tokens) {
        const rv = el("button", { type: "button", text: "Revoke", title: "The token stops working at once" });
        rv.onclick = async () => {
          if (!confirm(`Revoke the token "${t.name}"?\n\nThe assistant that uses it can no longer connect.`)) return;
          try { await NX.api("DELETE", "/api/mcp/tokens/" + encodeURIComponent(t.id)); msg.textContent = `"${t.name}" revoked.`; load(); }
          catch (e) { msg.textContent = e.message; }
        };
        table.append(el("tr", {}, el("td", { text: t.name }), el("td", { text: t.scopes.join(", ") }), el("td", { text: day(t.created) }),
          el("td", { text: day(t.last_used) || "never" }), el("td", { text: day(t.expires) || "never" }), el("td", {}, rv)));
      }
    };
    const load = async () => { try { render(await NX.api("GET", "/api/mcp/tokens")); } catch (e) { msg.textContent = e.message; } };

    make.onclick = async () => {
      const scopes = ["read", ...[wr, stn].filter((c) => c.checked).map((c) => c.value)];
      try {
        const j = await NX.api("POST", "/api/mcp/tokens", { name: name.value, scopes, expires_days: Number(exp.value) });
        tokBox.value = j.token; cp.disabled = false; name.value = ""; last = { token: j.token, name: j.info.name };
        msg.textContent = `Token "${j.info.name}" made. Copy it now: it is not shown again.`;
        load();
      } catch (e) { msg.textContent = e.message; }
    };
    cp.onclick = async () => { try { await copy(tokBox.value); msg.textContent = "Copied."; } catch (e) { msg.textContent = "Copy it by hand: " + e.message; } };

    if (last) { tokBox.value = last.token; cp.disabled = false; msg.textContent = `The token "${last.name}" (copy it now: it is not shown again after the page is reloaded).`; }
    box.append(el("fieldset", { class: "optgrp" }, el("legend", { text: "Access tokens" }),
      el("p", { class: "small", text: "Every assistant needs a token, also on the local network. Give each assistant (or each person) its own token, so you can revoke one without the others. Anyone who has a token can use this receiver as its scopes allow: keep tokens as secret as passwords." }),
      state, addr,
      el("div", { class: "row aimake" }, name, rdl, wrl, stnl, exp, make),
      el("div", { class: "row" }, tokBox, cp, msg),
      table));
    load();
  };
})();
