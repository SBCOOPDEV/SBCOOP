// SB COOP launcher interface. Talks to Go only through window.sbCall(method, args) -> Promise.
"use strict";
(function () {
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => Array.from(el.querySelectorAll(s));
  const icon = (n) => `img/icons/${n}.png`;
  const esc = (s) => String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  const ST_ICON = { ok: "check", warn: "warning", bad: "error", idle: "info" };
  const stLabel = (st, text) => `<span class="st ${st}"><img src="${icon(ST_ICON[st] || "info")}" alt="">${esc(text)}</span>`;

  let relayTimer = null;
  let settings = null;
  let relayRunning = false;
  let current = "home";

  function toast(msg) {
    if (!msg) return;
    const t = $("#toast");
    t.textContent = msg; t.hidden = false;
    clearTimeout(toast.h); toast.h = setTimeout(() => (t.hidden = true), 5000);
  }
  // Calls Go; errors are shown in a toast and give null.
  async function call(method, args) {
    try { return await window.sbCall(method, args); } catch (e) { toast(e && e.message ? e.message : String(e)); return null; }
  }
  // Same, with the button shown as busy while it runs.
  async function busy(btn, label, fn) {
    const old = btn.textContent;
    btn.disabled = true; btn.classList.add("busy"); btn.textContent = label;
    try { return await fn(); } finally { btn.disabled = false; btn.classList.remove("busy"); btn.textContent = old; }
  }

  // ---------- navigation ----------
  function show(name) {
    current = name;
    $$(".screen").forEach((s) => s.classList.toggle("active", s.id === "screen-" + name));
    $$(".nav button").forEach((b) => {
      if (b.dataset.screen === name) b.setAttribute("aria-current", "page"); else b.removeAttribute("aria-current");
    });
    clearInterval(relayTimer);
    if (name === "home") loadHome();
    if (name === "multiplayer") { loadRelay(); relayTimer = setInterval(loadRelay, 500); }
    if (name === "install") loadInstall();
    if (name === "tools") loadTools();
    if (name === "settings") loadSettings();
    if (name === "about") loadAbout();
  }
  $$(".nav button").forEach((b) => b.addEventListener("click", () => show(b.dataset.screen)));

  function modal(title, bodyHtml, buttons) {
    $("#modalTitle").textContent = title;
    $("#modalBody").innerHTML = bodyHtml;
    const acts = $("#modalActions"); acts.innerHTML = "";
    buttons.forEach((b) => {
      const el = document.createElement("button");
      el.className = "btn" + (b.primary ? " primary" : "");
      el.textContent = b.label;
      el.addEventListener("click", () => { $("#modal").hidden = true; if (b.run) b.run(); });
      acts.appendChild(el);
    });
    $("#modal").hidden = false;
    if (acts.lastChild) acts.lastChild.focus();
  }
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") $("#modal").hidden = true; });

  function setSessionPill(s) {
    const pill = $("#railSession");
    $(".dot", pill).className = "dot" + (s && s.running ? " " + (s.state || "on") : "");
    $(".txt", pill).textContent = s && s.running ? s.title : "No session";
  }

  // ---------- small, safe markdown (patch notes) ----------
  function inline(s) {
    return s.replace(/`([^`]+)`/g, "<code>$1</code>")
      .replace(/\*\*([^*]+)\*\*/g, "<b>$1</b>")
      .replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, "$1");
  }
  function markdown(src) {
    const lines = esc(String(src || "").slice(0, 8000)).split(/\r?\n/);
    let html = "", inList = false, para = [];
    const flush = () => { if (para.length) { html += `<p>${inline(para.join(" "))}</p>`; para = []; } };
    const closeList = () => { if (inList) { html += "</ul>"; inList = false; } };
    for (const raw of lines) {
      const l = raw.trim();
      let m;
      if (!l) { flush(); closeList(); continue; }
      if ((m = l.match(/^#{1,2}\s+(.*)$/))) { flush(); closeList(); html += `<h3>${inline(m[1])}</h3>`; continue; }
      if ((m = l.match(/^#{3,6}\s+(.*)$/))) { flush(); closeList(); html += `<h4>${inline(m[1])}</h4>`; continue; }
      if ((m = l.match(/^[-*+]\s+(.*)$/))) { flush(); if (!inList) { html += "<ul>"; inList = true; } html += `<li>${inline(m[1])}</li>`; continue; }
      closeList(); para.push(l);
    }
    flush(); closeList();
    return html;
  }

  // ---------- HOME ----------
  async function loadHome() {
    const o = await call("overview");
    if (!o) return;
    $("#railVersion").textContent = "Launcher " + o.launcher.version;
    $("#navUpdateBadge").hidden = !(o.mod.state === "update" || o.launcher.update);
    setSessionPill(o.session);
    const canPlay = o.game.found && o.ue4ss.state === "ok" && o.mod.state !== "missing";
    $("#playBtn").disabled = !canPlay;
    $("#playSub").innerHTML = canPlay
      ? `Security Breach with SB COOP ${esc(o.mod.installed)}<span class="sub">${esc(o.game.store)} version</span>`
      : o.game.found ? "Install what is missing below to play" : "Security Breach was not found";
    const ue = o.ue4ss.state;
    const rows = [
      { ic: "gamepad", what: "Game", detail: o.game.found ? `${o.game.store}, ${o.game.path}` : "Not found on this PC",
        st: o.game.found ? stLabel("ok", "Found") : `<button class="btn" data-go="settings">Choose folder</button>` },
      { ic: "code", what: "UE4SS mod loader",
        detail: ue === "ok" ? `Version ${o.ue4ss.version}` : ue === "missing" ? "Version 4.0.0 is needed" : `${o.ue4ss.version}: 4.0.0 is needed`,
        st: ue === "ok" ? stLabel("ok", "Installed") : `<button class="btn primary" data-go="install">Install</button>` },
      { ic: "players", what: "SB COOP mod",
        detail: o.mod.state === "missing" ? "Not installed" : o.mod.state === "update" ? `${o.mod.installed} installed, ${o.mod.available} available` : `Version ${o.mod.installed}`,
        st: o.mod.state === "ok" ? stLabel("ok", "Installed") : `<button class="btn primary" data-go="install">${o.mod.state === "update" && o.mod.newer ? "Update" : "Install"}</button>` },
      { ic: "network", what: "Multiplayer", detail: o.session.running ? o.session.detail : "Host, join or test alone",
        st: o.session.running ? stLabel(o.session.state === "on" ? "ok" : o.session.state === "err" ? "bad" : "warn", o.session.title) : `<button class="btn" data-go="multiplayer">Set up</button>` },
    ];
    $("#homeChecks").innerHTML = rows.map((r) => `<li><img class="ic" src="${icon(r.ic)}" alt=""><div><div class="what">${esc(r.what)}</div><div class="detail" title="${esc(r.detail)}">${esc(r.detail)}</div></div><div>${r.st}</div></li>`).join("");
    $$("#homeChecks [data-go]").forEach((b) => b.addEventListener("click", () => show(b.dataset.go)));
    const n = o.news;
    $("#newsTitle").textContent = `What's new: ${n.title}`;
    $("#newsMeta").textContent = n.source === "github"
      ? `Patch notes from GitHub${n.date ? ", " + n.date : ""}`
      : "Patch notes of this version. Notes from GitHub appear here after the first release.";
    $("#newsBody").innerHTML = markdown(n.markdown);
  }
  $("#playBtn").addEventListener("click", async () => { const r = await call("play"); if (r) toast(r.message); });

  // ---------- MULTIPLAYER ----------
  const MODE_HINT = {
    host: "You run the session. Friends need your address, the port and the password.",
    join: "Connect to a friend who is hosting.",
    solo: "No network. Ghost players replay your moves so you can check the puppets alone.",
  };
  const START_LABEL = { host: "Start hosting", join: "Join", solo: "Start solo test" };
  function modeNow() { const r = $('#mpForm input[name="mode"]:checked'); return r ? r.value : "host"; }
  function applyMode(mode) {
    $("#modeHint").textContent = MODE_HINT[mode];
    $$("#mpForm [data-for]").forEach((el) => { el.hidden = !el.dataset.for.split(" ").includes(mode); });
    if (!relayRunning) $("#startBtn").textContent = START_LABEL[mode];
  }
  function relayCfg() {
    return { mode: modeNow(), ip: $("#fIp").value.trim(), port: parseInt($("#fPort").value, 10) || 0, password: $("#fPass").value,
      name: $("#fName").value.trim(), copy: $("#fCopy").value, ghosts: parseInt($("#fGhosts").value, 10) };
  }
  function validate(c) {
    if (!/^[\x20-\x7e]{0,32}$/.test(c.name)) return "Use 32 plain letters or numbers at most for your name, without accents.";
    if (c.mode === "solo") return "";
    if (!(c.port >= 1024 && c.port <= 65535)) return "The port must be between 1024 and 65535.";
    if (c.password.length < 4) return "The password needs at least 4 characters.";
    if (c.mode === "join" && !c.ip) return "Enter the host address.";
    return "";
  }
  async function initRelayForm() {
    settings = await call("settingsGet");
    if (!settings) return;
    const r = settings.relay;
    $(`#mpForm input[name="mode"][value="${r.mode}"]`).checked = true;
    $("#fIp").value = r.ip || ""; $("#fPort").value = r.port; $("#fPass").value = r.password || "";
    $("#fName").value = r.name || ""; $("#fCopy").value = r.copy; $("#fGhosts").value = String(r.ghosts);
    applyMode(r.mode);
  }
  $$('#mpForm input[name="mode"]').forEach((i) => i.addEventListener("change", () => applyMode(i.value)));
  $("#showPass").addEventListener("click", () => {
    const p = $("#fPass"); const vis = p.type === "password"; p.type = vis ? "text" : "password";
    $("#showPass").textContent = vis ? "Hide" : "Show";
  });
  $("#mpForm").addEventListener("submit", async (e) => {
    e.preventDefault();
    const btn = $("#startBtn");
    if (relayRunning) { await busy(btn, "Stopping…", () => call("relayStop")); loadRelay(); return; }
    const c = relayCfg(); const err = validate(c);
    if (err) { toast(err); return; }
    await busy(btn, "Starting…", () => call("relayStart", c));
    loadRelay();
  });
  $("#testConnBtn").addEventListener("click", async (e) => {
    const c = relayCfg();
    if (!c.ip) { toast("Enter the host address."); return; }
    const r = await busy(e.currentTarget, "Testing…", () => call("testConnection", { ip: c.ip, port: c.port }));
    if (r) toast(r.message);
  });
  $("#copyLog").addEventListener("click", () => {
    const txt = $("#relayLog").innerText;
    if (navigator.clipboard) navigator.clipboard.writeText(txt).then(() => toast("Log copied."), () => toast("Could not copy the log."));
  });
  async function loadRelay() {
    const s = await call("relayStatus");
    if (!s) return;
    relayRunning = s.running;
    setSessionPill(s);
    $$("#mpForm input, #mpForm select").forEach((el) => (el.disabled = s.running));
    const btn = $("#startBtn");
    if (!btn.classList.contains("busy")) btn.textContent = s.running ? "Stop" : START_LABEL[modeNow()];
    btn.classList.toggle("primary", !s.running);
    btn.classList.toggle("danger", s.running);
    const st = $("#sessState"); st.textContent = s.title; st.className = "state " + (s.running ? s.state : "");
    $("#sessSub").textContent = s.detail;
    $("#sessRate").innerHTML = s.rate != null ? `<b>${Number(s.rate).toFixed(1)}</b>positions/s` : "";
    const rows = [];
    for (let id = 1; id <= 4; id++) {
      const p = s.players.find((x) => x.id === id);
      if (p) rows.push(`<tr><td><span class="pnum p${id}">${id}</span></td><td>${esc(p.name)}</td><td class="sub">${esc(p.role)}</td><td class="num">${p.ping == null ? '<span class="sub">-</span>' : `<span class="ping"><img src="${icon(p.ping < 80 ? "signal-strong" : "signal")}" alt="">${p.ping} ms</span>`}</td></tr>`);
      else rows.push(`<tr><td><span class="pnum p${id} off">${id}</span></td><td class="empty" colspan="3">Free slot</td></tr>`);
    }
    $("#playersTbl tbody").innerHTML = rows.join("");
    const addrs = s.addresses || [];
    const addrKey = JSON.stringify(addrs);
    if ($("#hostAddrs").dataset.key !== addrKey) {
      $("#hostAddrs").dataset.key = addrKey;
      $("#hostAddrs").innerHTML = addrs.length
        ? `<div class="sub">Share one of these with your friends:</div>` + addrs.map((a) =>
          `<div class="row"><span class="k">${esc(a.label)}</span><span class="v">${esc(a.ip)}</span><button type="button" class="ghost-btn" data-copy="${esc(a.ip)}">Copy</button></div>`).join("")
        : `<div class="sub">No network address found on this PC.</div>`;
      $$("#hostAddrs [data-copy]").forEach((b) => b.addEventListener("click", () => navigator.clipboard && navigator.clipboard.writeText(b.dataset.copy).then(() => toast("Address copied."))));
    }
    const log = $("#relayLog");
    const atBottom = log.scrollHeight - log.scrollTop - log.clientHeight < 8;
    log.innerHTML = s.log.length ? s.log.map((l) => `${l[0] ? `<span class="t">[${esc(l[0])}]</span> ` : ""}<span class="${esc(l[2] || "")}">${esc(l[1])}</span>`).join("\n")
      : '<span class="t">The relay log appears here once a session starts.</span>';
    if (atBottom) log.scrollTop = log.scrollHeight;
  }

  // ---------- INSTALL ----------
  let zipKind = "";
  async function loadInstall() {
    const r = await call("installStatus");
    if (!r) return;
    $("#installList").innerHTML = r.items.map((it) => `
      <div class="panel item">
        <img src="${icon(it.icon)}" alt="">
        <div><div class="name">${esc(it.name)}</div>
          <div class="meta">${(it.meta || []).map((m) => (m.includes("\\") || m.startsWith("/") ? `<span class="mono">${esc(m)}</span>` : esc(m))).join("<br>")}</div>
          ${it.note ? `<div class="note">${esc(it.note)}</div>` : ""}</div>
        <div class="right">${stLabel(it.state, it.label)}${(it.actions || []).map((a) =>
          `<button class="btn${a.primary ? " primary" : ""}" data-act="${esc(a.id)}" data-zip="${esc(a.zip || "")}" data-label="${esc(a.label)}">${esc(a.label)}</button>`).join("")}</div>
      </div>`).join("");
    $("#backupsTbl tbody").innerHTML = r.backups.length ? r.backups.map((b) =>
      `<tr><td>${esc(b.version)}</td><td>${esc(b.date)}</td><td>${esc(b.size)}</td><td><button class="ghost-btn" data-restore="${esc(b.file)}" data-version="${esc(b.version)}">Restore</button></td></tr>`).join("")
      : `<tr><td colspan="4" class="sub">No backup yet. One is made before each install.</td></tr>`;
    $$("#installList [data-act]").forEach((b) => b.addEventListener("click", () => installAction(b)));
    $$("#backupsTbl [data-restore]").forEach((b) => b.addEventListener("click", () => modal(`Restore SB COOP ${b.dataset.version}?`,
      `<p>The mod installed now is backed up first, so you can come back to it. Close the game before restoring.</p>`,
      [{ label: "Cancel" }, { label: "Restore", primary: true, run: async () => {
        const res = await call("restoreBackup", { file: b.dataset.restore }); if (res) toast(res.message); loadInstall();
      } }])));
  }
  async function runAction(btn, method, args, working) {
    const res = await busy(btn, working, () => call(method, args));
    if (res && res.message) toast(res.message);
    loadInstall(); refreshBadge();
  }
  function installAction(btn) {
    const id = btn.dataset.act;
    if (btn.dataset.zip) { zipKind = btn.dataset.zip; $("#zipPicker").value = ""; $("#zipPicker").click(); return; }
    if (id === "goSettings") { show("settings"); return; }
    if (id === "checkUpdates") { runAction(btn, "checkUpdates", null, "Checking…"); return; }
    const what = { installMod: "the SB COOP mod", installUE4SS: "UE4SS", updateLauncher: "the launcher" }[id];
    if (!what) return;
    const body = id === "updateLauncher"
      ? `<p>The launcher downloads the new version, checks it, then restarts. A running session stops.</p>`
      : `<p>${id === "installMod" ? "The mod installed now is backed up first, so you can go back at any time." : "Your UE4SS settings and other mods are kept."}</p>`;
    modal(`${btn.dataset.label}?`, body + `
      <ul class="verify">
        <li><img src="${icon("check")}" alt="">Update list signed by SB COOP</li>
        <li><img src="${icon("shield")}" alt="">Download checked (size and SHA-256) before install</li>
        ${id === "updateLauncher" ? "" : `<li><img src="${icon("warning")}" alt="">Close the game first</li>`}
      </ul>`,
      [{ label: "Cancel" }, { label: "Install", primary: true, run: () => runAction(btn, id, null, "Installing…") }]);
  }
  $("#zipPicker").addEventListener("change", () => {
    const f = $("#zipPicker").files[0];
    if (!f) return;
    const what = zipKind === "ue4ss" ? "UE4SS" : "the SB COOP mod";
    modal(`Install ${what} from this file?`,
      `<p class="mono">${esc(f.name)}</p><p>${zipKind === "mod" ? "The mod installed now is backed up first." : "Your UE4SS settings and other mods are kept."} This file is not checked by the signed update list: only use files you trust.</p>`,
      [{ label: "Cancel" }, { label: "Install", primary: true, run: () => {
        const reader = new FileReader();
        reader.onload = async () => {
          const data = String(reader.result).split(",")[1] || "";
          toast("Installing…");
          const res = await call("installFromZip", { kind: zipKind, name: f.name, data });
          if (res) toast(res.message);
          loadInstall(); refreshBadge();
        };
        reader.readAsDataURL(f);
      } }]);
  });
  async function refreshBadge() {
    const o = await call("overview");
    if (o) $("#navUpdateBadge").hidden = !(o.mod.state === "update" || o.launcher.update);
  }

  // ---------- TOOLS ----------
  async function loadTools() {
    const t = await call("tools");
    if (!t) return;
    $("#lastSaveBackup").textContent = t.lastSaveBackup;
    $("#logFiles").innerHTML = t.logFiles.map((f) => `<li>${esc(f)}</li>`).join("");
  }
  $("#saveBackupBtn").addEventListener("click", async (e) => {
    const r = await busy(e.currentTarget, "Copying…", () => call("backupSaves")); if (r) toast(r.message); loadTools();
  });
  $("#exportLogsBtn").addEventListener("click", async (e) => {
    const r = await busy(e.currentTarget, "Exporting…", () => call("exportLogs")); if (r) toast(r.message);
  });
  $$("[data-open]").forEach((b) => b.addEventListener("click", () => call("openFolder", { name: b.dataset.open })));
  $("#portTestBtn").addEventListener("click", async (e) => {
    const port = parseInt($("#tPort").value, 10) || 0;
    const r = await busy(e.currentTarget, "Testing…", () => call("portTest", { port }));
    if (!r) return;
    const box = $("#portResult");
    box.innerHTML = r.lines.map((l) => stLabel(l.state, l.text)).join("");
    box.hidden = false;
  });

  // ---------- SETTINGS ----------
  async function loadSettings() {
    settings = await call("settingsGet");
    if (!settings) return;
    $("#sGame").value = settings.gameDir || "";
    $(`input[name="chan"][value="${settings.channel}"]`).checked = true;
    $("#sAuto").checked = settings.autoCheck;
    loadGames();
  }
  async function loadGames() {
    const g = await call("games");
    if (!g) return;
    $("#gamesFound").innerHTML = g.found.length
      ? g.found.map((x) => `<button type="button" class="${x.path === g.current.path ? "cur" : ""}" data-path="${esc(x.path)}"><span class="store">${esc(x.store)}</span><span class="p">${esc(x.path)}</span></button>`).join("")
      : `<span class="sub">No install found automatically.</span>`;
    $$("#gamesFound [data-path]").forEach((b) => b.addEventListener("click", () => { $("#sGame").value = b.dataset.path; saveGame(); }));
  }
  async function saveGame() {
    const r = await call("setGameDir", { path: $("#sGame").value });
    if (r) { toast(r.message); $("#sGame").value = r.path; loadGames(); }
  }
  $("#saveGameBtn").addEventListener("click", saveGame);
  $("#detectBtn").addEventListener("click", async () => { await loadGames(); toast("Search done."); });
  $$('input[name="chan"]').forEach((i) => i.addEventListener("change", () => call("settingsSet", { channel: i.value })));
  $("#sAuto").addEventListener("change", (e) => call("settingsSet", { autoCheck: e.target.checked }));

  // ---------- ABOUT ----------
  async function loadAbout() {
    const a = await call("about");
    if (!a) return;
    const kv = (rows) => rows.map((r) => `<dt>${esc(r[0])}</dt><dd>${esc(r[1])}</dd>`).join("");
    $("#aboutVersions").innerHTML = kv(a.versions);
    $("#aboutLicenses").innerHTML = kv(a.licenses);
  }

  // ---------- external links (Go keeps the allowed addresses; the page only sends a name) ----------
  $$("[data-link]").forEach((b) => b.addEventListener("click", async () => {
    const r = await call("openLink", { id: b.dataset.link });
    if (r && r.message) toast(r.message);
  }));

  // ---------- start ----------
  async function start() {
    const o = await call("overview");
    if (o) {
      $("#railVersion").textContent = "Launcher " + o.launcher.version;
      $("#navUpdateBadge").hidden = !(o.mod.state === "update" || o.launcher.update);
      setSessionPill(o.session);
    }
    await initRelayForm();
    const q = new URLSearchParams(location.search);
    show(q.get("screen") || "home");
    if (!q.get("screen") || q.get("screen") === "home") {
      const b = $("#playBtn"); b.classList.add("boot"); setTimeout(() => b.classList.remove("boot"), 1200);
    }
    if (q.get("porttest")) setTimeout(() => $("#portTestBtn").click(), 50);
    // keeps the rail and Home up to date (relay started elsewhere, update found at startup)
    setInterval(async () => {
      if (current === "multiplayer") return;
      const s = await window.sbCall("relayStatus").catch(() => null);
      if (s) setSessionPill(s);
    }, 2000);
    setTimeout(refreshBadge, 4000);
  }
  start();
})();
