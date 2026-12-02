// Fake JS <-> Go bridge, used only when ui/index.html is opened on its own
// (design work). The launcher replaces this file: in the window, Go defines
// window.sbCall; with -devserver, a script that calls the real Go bridge.
(function () {
  if (typeof window.sbCall === "function") return;
  const state = { running: false, mode: "host" };
  const settings = { gameDir: "D:\\Steam\\steamapps\\common\\Quarters", channel: "stable", autoCheck: true,
    relay: { mode: "host", ip: "26.10.20.30", port: 7777, password: "pizza4", name: "Alex", copy: "A", ghosts: 3 } };
  const game = { store: "Steam", path: settings.gameDir };
  const api = {
    overview: () => ({ launcher: { version: "0.0.1", update: "" }, game: Object.assign({ found: true }, game),
      ue4ss: { state: "ok", version: "4.0.0" }, mod: { state: "ok", installed: "0.0.1", available: "" },
      news: { title: "SB COOP 0.0.1", version: "0.0.1", source: "builtin", markdown: "## SB COOP 0.0.1\n\n- Up to 4 players.\n- Press **F2** to hide or show the puppets." },
      session: api.relayStatus() }),
    play: () => ({ ok: true, message: "Starting Security Breach…" }),
    settingsGet: () => settings,
    settingsSet: () => ({ ok: true }),
    games: () => ({ current: game, found: [game] }),
    setGameDir: (a) => ({ ok: true, message: "Game folder saved (Steam).", path: a.path }),
    relayStatus: () => state.running
      ? { running: true, state: "on", title: "Hosting", detail: "Port 7777, game copy A.", rate: 18.2, log: [["18:52:01", "Host: listening on UDP port 7777.", ""]],
        players: [{ id: 1, name: "Alex", role: "Host (you)", ping: null }, { id: 2, name: "Lucas", role: "Client", ping: 24 }],
        addresses: [{ label: "Radmin VPN", ip: "26.10.20.30" }] }
      : { running: false, state: "idle", title: "Not running", detail: "Choose a session type, then start.", rate: null, log: [], players: [],
        addresses: [{ label: "Radmin VPN", ip: "26.10.20.30" }] },
    relayStart: () => { state.running = true; return { ok: true }; },
    relayStop: () => { state.running = false; return { ok: true }; },
    testConnection: (a) => ({ ok: true, message: `The host at ${a.ip}:${a.port} answered. The port is open.` }),
    installStatus: () => ({ items: [
      { id: "game", icon: "gamepad", name: "Security Breach", state: "ok", label: "Found", meta: ["Steam", settings.gameDir], actions: [] },
      { id: "ue4ss", icon: "code", name: "UE4SS 4.0.0", state: "ok", label: "Installed", meta: ["Mod loader needed by SB COOP"], actions: [] },
      { id: "mod", icon: "players", name: "SB COOP mod", state: "ok", label: "Up to date", meta: ["Installed 0.0.1"],
        actions: [{ id: "zipMod", label: "Install from zip…", zip: "mod" }] },
      { id: "launcher", icon: "ticket-sb", name: "Launcher 0.0.1", state: "idle", label: "Updates not set up",
        meta: ["Automatic updates start with the first release on GitHub."], actions: [] },
    ], backups: [] }),
    checkUpdates: () => ({ ok: true, message: "Update list checked." }),
    installFromZip: () => ({ ok: true, message: "SB COOP 0.0.1 installed." }),
    restoreBackup: () => ({ ok: true, message: "Restored." }),
    tools: () => ({ lastSaveBackup: "No backup yet.", logFiles: ["research_log_A.txt", "relais_log_A.txt", "UE4SS.log", "launcher.log"] }),
    backupSaves: () => ({ ok: true, message: "3 save file(s) copied." }),
    exportLogs: () => ({ ok: true, message: "4 log file(s) saved." }),
    openFolder: () => ({ ok: true }),
    portTest: (a) => ({ lines: [{ state: "ok", text: `Port ${a.port} is free on this PC.` }] }),
    about: () => ({ versions: [["Launcher", "0.0.1"]], licenses: [["SB COOP", "GNU GPL v3.0"]], repo: "https://github.com/SBCOOPDEV/SBCOOP" }),
    openLink: () => ({ ok: true, message: "" }),
  };
  window.sbCall = function (method, args) {
    return new Promise((resolve, reject) => {
      const fn = api[method];
      if (!fn) { reject(new Error("Unknown method " + method)); return; }
      setTimeout(() => resolve(JSON.parse(JSON.stringify(fn(args || {})))), 10);
    });
  };
})();
