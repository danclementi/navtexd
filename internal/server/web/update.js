// The update notice and the one-click upgrade (SERVER_DESIGN §61), for administrators only. A pill in the bottom bar
// says when a newer version has been released; the About box shows what is new and installs it.
(() => {
  const NX = window.NX, $ = NX.$;
  let st = null;
  const when = (ms) => new Date(ms).toISOString().slice(0, 16).replace("T", " ") + " UTC";
  function show(m) {
    st = m;
    const admin = NX.state.role === "admin";
    const pill = $("b-update");
    pill.hidden = !(admin && m && m.newer && !m.installed);
    if (m && m.newer) pill.textContent = "v" + m.latest + " available";
    $("upd").hidden = !(admin && m);
    if (!admin || !m) return;
    let s;
    if (m.installed) s = "v" + m.installed + " is in place; navtexd is restarting.";
    else if (m.newer) s = "v" + m.latest + " has been released" + (m.published ? " (" + when(m.published).slice(0, 10) + ")" : "") + ". This is v" + m.current + ".";
    else if (m.latest) s = "This is the latest version (v" + m.current + ").";
    else s = m.check ? "navtexd checks once a day whether a newer version has been released." : "The daily check for a newer version is off (update.check).";
    if (m.checked && !m.installed) s += " Last checked " + when(m.checked) + ".";
    $("upd-status").textContent = s;
    const notes = $("upd-notes");
    notes.hidden = !(m.newer && m.notes);
    notes.textContent = m.newer ? m.notes || "" : "";
    const msg = [];
    if (m.busy) msg.push(m.busy[0].toUpperCase() + m.busy.slice(1) + "…");
    if (m.error) msg.push(m.error);
    if (m.newer && !m.can_install && m.why_not) msg.push("It cannot be installed from here: " + m.why_not + ".");
    $("upd-msg").replaceChildren();
    if (m.newer && m.url) {
      const a = document.createElement("a");
      a.href = m.url; a.target = "_blank"; a.rel = "noopener"; a.textContent = "Release page";
      $("upd-msg").append(a, msg.length ? " · " : "");
    }
    $("upd-msg").append(msg.join(" "));
    const busy = !!(m.busy || m.installed);
    const inst = $("upd-install");
    inst.hidden = !(m.newer && m.can_install);
    inst.textContent = "Install v" + m.latest + " and restart";
    inst.disabled = busy;
    $("upd-check").disabled = busy;
    const back = $("upd-back");
    back.hidden = !m.previous || m.newer && m.can_install;
    back.textContent = "Go back to v" + m.previous;
    back.disabled = busy;
  }
  async function load() {
    if (NX.state.role !== "admin") { show(null); return; }
    try { show(await NX.api("GET", "/api/update")); } catch (e) { /* an older server */ }
  }
  NX.listen("hello", load);
  NX.listen("update", show);
  $("b-update").onclick = () => $("about-ver").click();
  $("upd-check").onclick = async () => {
    $("upd-check").disabled = true;
    try { show(await NX.api("POST", "/api/update/check")); } catch (e) { alert(e.message); } finally { $("upd-check").disabled = !!(st && (st.busy || st.installed)); }
  };
  $("upd-install").onclick = async () => {
    if (!st || !confirm("Install navtexd v" + st.latest + "?\n\nThe settings and the message log are saved first, and this version is kept so you can go back. navtexd then restarts; decoding stops for a few seconds and this page reloads by itself.")) return;
    try { show(await NX.api("POST", "/api/update/install")); } catch (e) { alert(e.message); }
  };
  $("upd-back").onclick = async () => {
    if (!st || !confirm("Go back to navtexd v" + st.previous + "?\n\nThe settings saved when v" + st.previous + " was upgraded are put back (changes made since then are lost); the message log is kept as it is. navtexd then restarts.")) return;
    try { show(await NX.api("POST", "/api/update/rollback")); } catch (e) { alert(e.message); }
  };
})();
