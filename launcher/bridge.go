package main

// Bridge between the interface (ui/app.js) and Go. The page calls
// window.sbCall(method, args); every method below answers with JSON. Calls
// run outside the window thread, so slow ones (downloads, tests) never freeze
// the window.

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"sbcoop/launcher/internal/update"
)

const (
	manifestURL    = "https://github.com/SBCOOPDEV/SBCOOP/releases/latest/download/manifest.json"
	manifestSigURL = manifestURL + ".sig"
	webview2URL    = "https://developer.microsoft.com/microsoft-edge/webview2"
	maxUploadZip   = 200 << 20
	relayLogLines  = 300
)

// Public key of the update signatures (ed25519, base64). Written at build time
// from the key made by sbcoop-release keygen; empty = updates not set up yet.
//
//go:embed update_key.pub
var embeddedUpdateKey string

// Links the page may open: the page sends a name, never an address.
var allowedLinks = map[string]string{
	"discord":  "https://discord.gg/Pc4rgRvV3r",
	"github":   "https://github.com/SBCOOPDEV/SBCOOP",
	"releases": releasesPage,
	"webview2": webview2URL,
	"ue4ss":    "https://github.com/UE4SS-RE/RE-UE4SS",
}

// ---------------------------------------------------------------------------
// Relay log kept for the interface
// ---------------------------------------------------------------------------

type logBuffer struct {
	mu    sync.Mutex
	lines []string
	max   int
}

func newLogBuffer(n int) *logBuffer { return &logBuffer{max: n} }

func (l *logBuffer) add(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
	if len(l.lines) > l.max {
		l.lines = append([]string(nil), l.lines[len(l.lines)-l.max:]...)
	}
}

func (l *logBuffer) entries() [][]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([][]string, 0, len(l.lines))
	for _, line := range l.lines {
		t, msg := "", line
		if len(line) > 11 && line[0] == '[' && line[9] == ']' {
			t, msg = line[1:9], line[11:]
		}
		cls := ""
		low := strings.ToLower(msg)
		switch {
		case strings.Contains(low, "error") || strings.Contains(low, "could not") || strings.Contains(low, "refused"):
			cls = "e"
		case strings.Contains(low, "wrong password") || strings.Contains(low, "lost") || strings.Contains(low, "ignored") || strings.Contains(low, "stopped answering"):
			cls = "w"
		}
		out = append(out, []string{t, msg, cls})
	}
	return out
}

// ---------------------------------------------------------------------------
// Bridge state
// ---------------------------------------------------------------------------

type bridge struct {
	mu       sync.Mutex
	dataDir  string
	settings appSettings
	notes    *notesStore
	pubKey   ed25519.PublicKey

	manifest    *update.Manifest
	manifestErr string
	checkedAt   time.Time
	busy        string // long operation running (one at a time)

	relay     *relay
	relayCfg  config
	relayStop chan struct{}
	relayDone chan struct{}
	relayLog  *logBuffer
	relayErr  string
	rateLast  uint64
	rateAt    time.Time
	rate      float64

	// platform (replaced in tests)
	openURL     func(string) error
	openPath    func(string) error
	gameRunning func() bool
	startGame   func(g gameInstall) error
	detect      func() []gameInstall
	documents   func() string
	downloads   func() string
	exePath     func() (string, error)
	quit        func() // closes the window (after a launcher update)
	now         func() time.Time

	restart bool // start the new launcher when the window closes
	logFile *os.File
}

func newBridge(dataDir string) *bridge {
	b := &bridge{
		dataDir: dataDir, settings: loadAppSettings(dataDir), notes: newNotesStore(dataDir),
		relayLog: newLogBuffer(relayLogLines), now: time.Now,
		openURL: platformOpenURL, openPath: platformOpenPath, gameRunning: platformGameRunning,
		startGame: platformStartGame, detect: func() []gameInstall { return detectGames(systemDetectEnv()) },
		documents: platformDocuments, downloads: platformDownloads, exePath: os.Executable, quit: func() {},
	}
	if k, err := update.ParsePublicKey(embeddedUpdateKey); err == nil {
		b.pubKey = k
	}
	os.MkdirAll(dataDir, 0o755)
	logPath := filepath.Join(dataDir, "launcher.log")
	if st, err := os.Stat(logPath); err == nil && st.Size() > 1<<20 {
		os.Rename(logPath, logPath+".1")
	}
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		b.logFile = f
	}
	b.logf("launcher %s started (%s/%s)", launcherVersion, runtime.GOOS, runtime.GOARCH)
	return b
}

func (b *bridge) logf(format string, args ...interface{}) {
	if b.logFile != nil {
		fmt.Fprintf(b.logFile, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	}
}

// Background work at start: patch notes and, if allowed, the update list.
func (b *bridge) startup() {
	b.notes.refresh(notesMaxAge, false)
	if b.settingsCopy().AutoCheck && b.pubKey != nil {
		go func() {
			if _, err := b.checkUpdates(); err != nil {
				b.logf("update check: %v", err)
			}
		}()
	}
}

// Stops the relay (BYE to the other players). Called when the window closes.
func (b *bridge) shutdown() {
	b.stopRelay()
	b.logf("launcher closed")
	if b.logFile != nil {
		b.logFile.Close()
	}
}

func (b *bridge) settingsCopy() appSettings {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.settings
}

func (b *bridge) saveSettings(change func(s *appSettings)) error {
	b.mu.Lock()
	change(&b.settings)
	b.settings.clean()
	s := b.settings
	b.mu.Unlock()
	return saveAppSettings(b.dataDir, s)
}

func (b *bridge) game() gameInstall { return pickGame(b.settingsCopy().GameDir, b.detect()) }

func (b *bridge) channel() *update.Channel {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.manifest == nil {
		return nil
	}
	return b.manifest.Channel(b.settings.Channel)
}

// Marks a long operation as running; refuses a second one.
func (b *bridge) begin(what string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.busy != "" {
		return fmt.Errorf("please wait: %s is still running", b.busy)
	}
	b.busy = what
	return nil
}

func (b *bridge) end() {
	b.mu.Lock()
	b.busy = ""
	b.mu.Unlock()
}

// ---------------------------------------------------------------------------
// Dispatcher
// ---------------------------------------------------------------------------

type okMsg struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

func decode(args json.RawMessage, v interface{}) error {
	if len(args) == 0 || string(args) == "null" {
		return nil
	}
	if err := json.Unmarshal(args, v); err != nil {
		return errors.New("invalid request")
	}
	return nil
}

func (b *bridge) call(method string, args json.RawMessage) (res interface{}, err error) {
	defer func() {
		if p := recover(); p != nil {
			b.logf("panic in %s: %v", method, p)
			res, err = nil, fmt.Errorf("internal error in %s", method)
		}
	}()
	switch method {
	case "overview":
		return b.overview(), nil
	case "play":
		return b.play()
	case "settingsGet":
		return b.settingsView(), nil
	case "settingsSet":
		return b.settingsSet(args)
	case "games":
		return b.gamesView(), nil
	case "setGameDir":
		var a struct{ Path string }
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		return b.setGameDir(a.Path)
	case "relayStatus":
		return b.relayStatus(), nil
	case "relayStart":
		var a relaySettings
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		return b.startRelay(a)
	case "relayStop":
		b.stopRelay()
		return okMsg{true, "Relay stopped."}, nil
	case "testConnection":
		var a struct {
			IP   string
			Port int
		}
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		ok, msg := testConnection(a.IP, a.Port, 3*time.Second)
		return okMsg{ok, msg}, nil
	case "installStatus":
		return b.installStatus(), nil
	case "checkUpdates":
		return b.checkUpdates()
	case "installMod":
		return b.installFromManifest("mod")
	case "installUE4SS":
		return b.installFromManifest("ue4ss")
	case "updateLauncher":
		return b.updateLauncher()
	case "installFromZip":
		var a struct{ Kind, Name, Data string }
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		return b.installFromZip(a.Kind, a.Data)
	case "restoreBackup":
		var a struct{ File string }
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		return b.restoreBackup(a.File)
	case "tools":
		return b.toolsView(), nil
	case "backupSaves":
		return b.backupSaves()
	case "exportLogs":
		return b.exportLogs()
	case "openFolder":
		var a struct{ Name string }
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		return b.openFolder(a.Name)
	case "portTest":
		var a struct{ Port int }
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		relayPort := 0
		if s, running := b.relaySnapshot(); running && s.isHost {
			relayPort = s.port
		}
		return map[string]interface{}{"lines": portTest(a.Port, relayPort, localIPs())}, nil
	case "about":
		return b.about(), nil
	case "openLink":
		var a struct{ ID string }
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		u, ok := allowedLinks[a.ID]
		if !ok {
			return nil, errors.New("unknown link")
		}
		if err := b.openURL(u); err != nil {
			return nil, fmt.Errorf("could not open the link: %v", err)
		}
		return okMsg{true, ""}, nil
	}
	return nil, fmt.Errorf("unknown method %s", method)
}

// ---------------------------------------------------------------------------
// Home
// ---------------------------------------------------------------------------

func (b *bridge) modState(g gameInstall) map[string]interface{} {
	m := map[string]interface{}{"state": "missing", "installed": "", "available": "", "newer": false}
	if g.Path != "" && isModDir(modDirOf(g.Path)) {
		m["state"], m["installed"] = "ok", modVersionIn(modDirOf(g.Path))
	}
	if ch := b.channel(); ch != nil && ch.Mod != nil {
		m["available"] = ch.Mod.Version
		// Every player needs the same mod as the others: any other version
		// (older, newer test build, unknown) is offered the published one.
		if m["state"] == "ok" && ch.Mod.Version != m["installed"].(string) {
			m["state"] = "update"
			m["newer"] = update.Compare(ch.Mod.Version, m["installed"].(string)) > 0
		}
	}
	return m
}

func (b *bridge) overview() map[string]interface{} {
	g := b.game()
	ue := ueMissing
	if g.Path != "" {
		ue = ue4ssStatus(win64Of(g.Path))
	}
	b.notes.refresh(notesMaxAge, false)
	launcherUpdate := ""
	if ch := b.channel(); ch != nil && ch.Launcher != nil && update.Compare(ch.Launcher.Version, launcherVersion) > 0 {
		launcherUpdate = ch.Launcher.Version
	}
	return map[string]interface{}{
		"launcher": map[string]interface{}{"version": launcherVersion, "update": launcherUpdate},
		"game":     map[string]interface{}{"found": g.Path != "", "store": g.Store, "path": g.Path},
		"ue4ss":    ue,
		"mod":      b.modState(g),
		"news":     b.notes.news(b.settingsCopy().Channel),
		"session":  b.relayStatus(),
	}
}

func (b *bridge) play() (interface{}, error) {
	g := b.game()
	if g.Path == "" {
		return nil, errors.New("Security Breach was not found. Choose its folder in Settings.")
	}
	if err := b.startGame(g); err != nil {
		return nil, fmt.Errorf("could not start the game: %v", err)
	}
	b.logf("game started (%s, %s)", g.Store, g.Path)
	return okMsg{true, "Starting Security Breach…"}, nil
}

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

func (b *bridge) settingsView() map[string]interface{} {
	s := b.settingsCopy()
	return map[string]interface{}{
		"gameDir": b.game().Path, "channel": s.Channel, "autoCheck": s.AutoCheck, "relay": s.Relay,
	}
}

func (b *bridge) settingsSet(args json.RawMessage) (interface{}, error) {
	var a struct {
		Channel   *string        `json:"channel"`
		AutoCheck *bool          `json:"autoCheck"`
		Relay     *relaySettings `json:"relay"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	err := b.saveSettings(func(s *appSettings) {
		if a.Channel != nil {
			s.Channel = *a.Channel
		}
		if a.AutoCheck != nil {
			s.AutoCheck = *a.AutoCheck
		}
		if a.Relay != nil {
			s.Relay = *a.Relay
		}
	})
	if err != nil {
		return nil, fmt.Errorf("could not save the settings: %v", err)
	}
	return okMsg{true, "Saved."}, nil
}

func (b *bridge) gamesView() map[string]interface{} {
	found := b.detect()
	cur := pickGame(b.settingsCopy().GameDir, found)
	if found == nil {
		found = []gameInstall{}
	}
	return map[string]interface{}{"current": cur, "found": found}
}

func (b *bridge) setGameDir(p string) (interface{}, error) {
	dir := normalizeGameDir(p)
	if dir == "" {
		return nil, errors.New("this folder does not contain Security Breach (fnaf9\\Binaries\\Win64 with the game was not found)")
	}
	if err := b.saveSettings(func(s *appSettings) { s.GameDir = dir }); err != nil {
		return nil, err
	}
	g := describeGameDir(dir, b.detect())
	return map[string]interface{}{"ok": true, "message": "Game folder saved (" + g.Store + ").", "path": dir}, nil
}

// ---------------------------------------------------------------------------
// Multiplayer
// ---------------------------------------------------------------------------

func (b *bridge) relaySnapshot() (status, bool) {
	b.mu.Lock()
	r := b.relay
	b.mu.Unlock()
	if r == nil {
		return status{}, false
	}
	s := r.snapshot()
	return s, s.running
}

func (b *bridge) startRelay(rs relaySettings) (interface{}, error) {
	b.mu.Lock()
	if b.relay != nil {
		b.mu.Unlock()
		return nil, errors.New("the relay is already running")
	}
	b.mu.Unlock()
	g := b.game()
	if g.Path == "" {
		return nil, errors.New("Security Breach was not found. Choose its folder in Settings.")
	}
	modDir := modDirOf(g.Path)
	if !isModDir(modDir) {
		return nil, errors.New("install the SB COOP mod first (Install & updates)")
	}
	c := config{port: rs.Port, password: rs.Password, inst: rs.Copy, dir: modDir, name: rs.Name}
	switch rs.Mode {
	case "host":
		c.host = true
	case "join":
		c.hostAddr = rs.IP
	case "solo":
		c.ghosts = rs.Ghosts
		if c.ghosts == 0 {
			c.ghosts = maxGhosts
		}
	default:
		return nil, errors.New("choose Host, Join or Solo test")
	}
	b.relayLog = newLogBuffer(relayLogLines)
	r, err := startRelay(c, b.relayLog.add)
	if err != nil {
		return nil, err
	}
	stop, done := make(chan struct{}), make(chan struct{})
	b.mu.Lock()
	b.relay, b.relayCfg, b.relayStop, b.relayDone, b.relayErr = r, c, stop, done, ""
	b.rateLast, b.rateAt, b.rate = 0, time.Now(), 0
	b.mu.Unlock()
	go func() {
		r.run(stop)
		close(done)
	}()
	b.saveSettings(func(s *appSettings) { s.Relay = rs })
	b.logf("relay started (%s, copy %s)", rs.Mode, c.inst)
	return okMsg{true, ""}, nil
}

func (b *bridge) stopRelay() {
	b.mu.Lock()
	r, stop, done := b.relay, b.relayStop, b.relayDone
	b.relay = nil
	b.mu.Unlock()
	if r == nil {
		return
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	b.logf("relay stopped")
}

func addressList() []map[string]string {
	out := []map[string]string{}
	for _, ip := range localIPs() {
		label := "Local network"
		if strings.HasPrefix(ip, "26.") {
			label = "Radmin VPN"
		}
		out = append(out, map[string]string{"label": label, "ip": ip})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i]["label"] == "Radmin VPN" && out[j]["label"] != "Radmin VPN" })
	return out
}

func (b *bridge) relayStatus() map[string]interface{} {
	s, running := b.relaySnapshot()
	b.mu.Lock()
	c := b.relayCfg
	if running {
		now := time.Now()
		if dt := now.Sub(b.rateAt).Seconds(); dt >= 1 {
			b.rate = float64(s.recv-b.rateLast) / dt
			b.rateLast, b.rateAt = s.recv, now
		}
	}
	rate := b.rate
	b.mu.Unlock()

	v := map[string]interface{}{
		"running": running, "state": "idle", "title": "Not running",
		"detail": "Choose a session type, then start.", "players": []interface{}{},
		"rate": nil, "log": b.relayLog.entries(), "addresses": addressList(),
	}
	if !running {
		return v
	}
	players := make([]map[string]interface{}, 0, len(s.players))
	for _, p := range s.players {
		var ping interface{}
		if p.PingMs >= 0 {
			ping = p.PingMs
		}
		players = append(players, map[string]interface{}{"id": p.ID, "name": p.Name, "role": p.Role, "ping": ping, "you": p.You})
	}
	v["players"] = players
	waitGame := ""
	if !s.ownSeen {
		waitGame = " Waiting for your game: start it and load a save."
	}
	switch {
	case s.ghosts > 0:
		v["state"], v["title"] = "on", "Solo test running"
		v["detail"] = fmt.Sprintf("%d ghost player(s) follow you in the game, game copy %s.%s", s.ghosts, c.inst, waitGame)
	case s.isHost:
		v["state"], v["title"] = "on", "Hosting"
		v["detail"] = fmt.Sprintf("Port %d, game copy %s. Friends join with one of your addresses.%s", s.port, c.inst, waitGame)
		v["rate"] = rate
	case s.connected:
		v["state"], v["title"] = "on", "Connected"
		v["detail"] = fmt.Sprintf("Player %d on %s, game copy %s.%s", s.myID, s.hostAddr, c.inst, waitGame)
		v["rate"] = rate
	case s.rejectMsg != "":
		v["state"], v["title"] = "err", "Refused by the host"
		v["detail"] = strings.ToUpper(s.rejectMsg[:1]) + s.rejectMsg[1:] + ". Check the password, then stop and start again."
	default:
		v["state"], v["title"] = "wait", "Connecting…"
		v["detail"] = "Waiting for the host at " + s.hostAddr + ". Trying again every 2 s."
	}
	return v
}

// ---------------------------------------------------------------------------
// Install & updates
// ---------------------------------------------------------------------------

func (b *bridge) backupsDir() string { return filepath.Join(b.dataDir, "backups") }

type uiAction struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Primary bool   `json:"primary,omitempty"`
	Zip     string `json:"zip,omitempty"` // "mod" or "ue4ss": pick a zip file on this PC
}

type uiItem struct {
	ID      string     `json:"id"`
	Icon    string     `json:"icon"`
	Name    string     `json:"name"`
	State   string     `json:"state"`
	Label   string     `json:"label"`
	Meta    []string   `json:"meta"`
	Note    string     `json:"note,omitempty"`
	Actions []uiAction `json:"actions"`
}

func sizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

func (b *bridge) installStatus() map[string]interface{} {
	found := b.detect()
	g := pickGame(b.settingsCopy().GameDir, found)
	ch := b.channel()
	var items []uiItem

	gi := uiItem{ID: "game", Icon: "gamepad", Name: "Security Breach", Actions: []uiAction{}}
	if g.Path != "" {
		gi.State, gi.Label, gi.Meta = "ok", "Found", []string{g.Store, g.Path}
		var others []string
		for _, f := range found {
			if !samePath(f.Path, g.Path) {
				others = append(others, f.Store+": "+f.Path)
			}
		}
		if len(others) > 0 {
			gi.Note = "Also found: " + strings.Join(others, "; ") + " (change it in Settings)"
		}
	} else {
		gi.State, gi.Label, gi.Meta = "bad", "Not found", []string{"Steam and Epic Games were searched"}
		gi.Actions = append(gi.Actions, uiAction{ID: "goSettings", Label: "Choose folder", Primary: true})
	}
	items = append(items, gi)

	ue := ueMissing
	if g.Path != "" {
		ue = ue4ssStatus(win64Of(g.Path))
	}
	ui := uiItem{ID: "ue4ss", Icon: "code", Name: "UE4SS " + requiredUE4SS, Meta: []string{"Mod loader needed by SB COOP"}, Actions: []uiAction{}}
	hasUE := ch != nil && ch.UE4SS != nil
	switch ue.State {
	case "ok":
		ui.State, ui.Label = "ok", "Installed"
		if hasUE {
			ui.Actions = append(ui.Actions, uiAction{ID: "installUE4SS", Label: "Repair"})
		}
	case "other":
		ui.State, ui.Label = "warn", "Other version"
		ui.Note = "Another UE4SS version is installed. SB COOP is tested with " + requiredUE4SS + "."
	case "old":
		ui.State, ui.Label = "warn", "Old version"
		ui.Note = "UE4SS 3 is installed (old layout). Remove it first: see the Guide."
	default:
		ui.State, ui.Label = "bad", "Not installed"
	}
	if g.Path != "" && ue.State != "ok" {
		if hasUE {
			ui.Actions = append(ui.Actions, uiAction{ID: "installUE4SS", Label: "Install " + ch.UE4SS.Version, Primary: true})
		}
		ui.Actions = append(ui.Actions, uiAction{ID: "zipUE4SS", Label: "Install from zip…", Zip: "ue4ss", Primary: !hasUE})
	}
	items = append(items, ui)

	ms := b.modState(g)
	mi := uiItem{ID: "mod", Icon: "players", Name: "SB COOP mod", Actions: []uiAction{}}
	switch ms["state"] {
	case "ok":
		mi.State, mi.Label = "ok", "Installed"
		if ch != nil && ch.Mod != nil {
			mi.Label = "Up to date"
		}
		mi.Meta = []string{"Installed " + ms["installed"].(string)}
	case "update":
		installed := ms["installed"].(string)
		if installed == "" {
			installed = "unknown version"
		}
		mi.Meta = []string{"Installed " + installed, fmt.Sprintf("Latest %s (%s), %s", ch.Mod.Version, b.settingsCopy().Channel, sizeText(ch.Mod.Size))}
		if ms["newer"].(bool) {
			mi.State, mi.Label = "warn", "Update available"
			mi.Actions = append(mi.Actions, uiAction{ID: "installMod", Label: "Update to " + ch.Mod.Version, Primary: true})
		} else {
			mi.State, mi.Label = "warn", "Different version"
			mi.Note = "All players need the same version. Install " + ch.Mod.Version + " to match the published release."
			mi.Actions = append(mi.Actions, uiAction{ID: "installMod", Label: "Install " + ch.Mod.Version, Primary: true})
		}
	default:
		mi.State, mi.Label = "bad", "Not installed"
		mi.Meta = []string{"Needs the game and UE4SS"}
		if ch != nil && ch.Mod != nil && g.Path != "" {
			mi.Actions = append(mi.Actions, uiAction{ID: "installMod", Label: "Install " + ch.Mod.Version, Primary: true})
		}
	}
	if g.Path != "" {
		mi.Actions = append(mi.Actions, uiAction{ID: "zipMod", Label: "Install from zip…", Zip: "mod",
			Primary: ms["state"] == "missing" && (ch == nil || ch.Mod == nil)})
	}
	items = append(items, mi)

	b.mu.Lock()
	checked, merr := b.checkedAt, b.manifestErr
	b.mu.Unlock()
	li := uiItem{ID: "launcher", Icon: "ticket-sb", Name: "Launcher " + launcherVersion, Actions: []uiAction{}}
	switch {
	case b.pubKey == nil:
		li.State, li.Label = "idle", "Updates not set up"
		li.Meta = []string{"Automatic updates start with the first release on GitHub."}
	case ch != nil && ch.Launcher != nil && update.Compare(ch.Launcher.Version, launcherVersion) > 0:
		li.State, li.Label = "warn", "Update available"
		li.Meta = []string{fmt.Sprintf("Version %s, %s", ch.Launcher.Version, sizeText(ch.Launcher.Size))}
		li.Actions = append(li.Actions, uiAction{ID: "updateLauncher", Label: "Update to " + ch.Launcher.Version, Primary: true})
	case merr == errNoRelease.Error():
		li.State, li.Label = "idle", "No release yet"
		li.Meta = []string{"Updates start with the first SB COOP release on GitHub."}
		li.Actions = append(li.Actions, uiAction{ID: "checkUpdates", Label: "Check now"})
	case merr != "":
		li.State, li.Label = "warn", "Check failed"
		li.Meta = []string{merr}
		li.Actions = append(li.Actions, uiAction{ID: "checkUpdates", Label: "Check now"})
	default:
		li.State, li.Label = "ok", "Up to date"
		if checked.IsZero() {
			li.State, li.Label = "idle", "Not checked yet"
			li.Meta = []string{"Click Check now to look for updates."}
		} else {
			li.Meta = []string{"Checked at " + checked.Format("15:04")}
		}
		li.Actions = append(li.Actions, uiAction{ID: "checkUpdates", Label: "Check now"})
	}
	items = append(items, li)

	backups := listBackups(b.backupsDir())
	view := make([]map[string]interface{}, 0, len(backups))
	for _, bk := range backups {
		view = append(view, map[string]interface{}{"file": bk.File, "version": bk.Version, "date": bk.Date, "size": sizeText(bk.Size)})
	}
	return map[string]interface{}{"items": items, "backups": view}
}

// Downloads and checks the signed update list.
func (b *bridge) checkUpdates() (interface{}, error) {
	if b.pubKey == nil {
		return nil, errors.New("updates are not set up in this launcher yet")
	}
	if err := b.begin("the update check"); err != nil {
		return nil, err
	}
	defer b.end()
	m, err := fetchManifest(b.pubKey)
	b.mu.Lock()
	b.checkedAt = b.now()
	if err != nil {
		b.manifestErr = err.Error()
	} else {
		b.manifest, b.manifestErr = m, ""
	}
	b.mu.Unlock()
	b.notes.refresh(0, true)
	if err != nil {
		b.logf("update check failed: %v", err)
		return nil, err
	}
	return okMsg{true, "Update list checked."}, nil
}

var errNoRelease = errors.New("no SB COOP release on GitHub yet")

var fetchManifest = func(pub ed25519.PublicKey) (*update.Manifest, error) {
	data, err := update.Get(manifestURL, 1<<20)
	if err != nil {
		if strings.Contains(err.Error(), "HTTP 404") {
			return nil, errNoRelease
		}
		return nil, fmt.Errorf("could not reach GitHub: %v", err)
	}
	sig, err := update.Get(manifestSigURL, 4096)
	if err != nil {
		return nil, fmt.Errorf("the signature of the update list is missing: %v", err)
	}
	return update.Verify(data, sig, pub)
}

// Downloads a checked file into the launcher's download folder.
var downloadComponent = func(c *update.Component, dest string) error { return update.Download(c, dest) }

func (b *bridge) installFromManifest(kind string) (interface{}, error) {
	ch := b.channel()
	if ch == nil {
		return nil, errors.New("check for updates first")
	}
	if ch.MinLauncher != "" && update.Compare(launcherVersion, ch.MinLauncher) < 0 {
		return nil, fmt.Errorf("update the launcher first (version %s or later is needed)", ch.MinLauncher)
	}
	comp := ch.Mod
	if kind == "ue4ss" {
		comp = ch.UE4SS
	}
	if comp == nil {
		return nil, errors.New("this file is not in the update list")
	}
	g := b.game()
	if g.Path == "" {
		return nil, errors.New("Security Breach was not found. Choose its folder in Settings.")
	}
	if b.gameRunning() {
		return nil, errors.New("close the game first")
	}
	if err := b.begin("an install"); err != nil {
		return nil, err
	}
	defer b.end()
	dest := filepath.Join(b.dataDir, "downloads", kind+"-"+comp.Version+".zip")
	os.MkdirAll(filepath.Dir(dest), 0o755)
	if err := downloadComponent(comp, dest); err != nil {
		return nil, err
	}
	defer os.Remove(dest)
	return b.installZipFile(kind, dest, g)
}

func (b *bridge) installZipFile(kind, zipPath string, g gameInstall) (interface{}, error) {
	switch kind {
	case "ue4ss":
		if err := installUE4SSZip(zipPath, win64Of(g.Path)); err != nil {
			return nil, err
		}
		st := ue4ssStatus(win64Of(g.Path))
		msg := "UE4SS installed."
		if st.State == "ok" {
			msg = "UE4SS " + st.Version + " installed."
		}
		b.logf("%s (%s)", msg, g.Path)
		return okMsg{true, msg}, nil
	case "mod":
		res, err := installModZip(zipPath, modDirOf(g.Path), b.backupsDir(), b.now())
		if err != nil {
			b.logf("mod install failed: %v", err)
			return nil, err
		}
		b.logf("%s backup=%s", res.Message, res.Backup)
		return okMsg{true, res.Message}, nil
	}
	return nil, errors.New("unknown install")
}

func (b *bridge) installFromZip(kind, data string) (interface{}, error) {
	if kind != "mod" && kind != "ue4ss" {
		return nil, errors.New("unknown install")
	}
	g := b.game()
	if g.Path == "" {
		return nil, errors.New("Security Breach was not found. Choose its folder in Settings.")
	}
	if b.gameRunning() {
		return nil, errors.New("close the game first")
	}
	if base64.StdEncoding.DecodedLen(len(data)) > maxUploadZip {
		return nil, errors.New("this file is too big")
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, errors.New("the file could not be read")
	}
	if err := b.begin("an install"); err != nil {
		return nil, err
	}
	defer b.end()
	tmp := filepath.Join(b.dataDir, "downloads", "local-"+kind+".zip")
	os.MkdirAll(filepath.Dir(tmp), 0o755)
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return nil, err
	}
	defer os.Remove(tmp)
	return b.installZipFile(kind, tmp, g)
}

func (b *bridge) restoreBackup(file string) (interface{}, error) {
	g := b.game()
	if g.Path == "" {
		return nil, errors.New("Security Breach was not found")
	}
	if b.gameRunning() {
		return nil, errors.New("close the game first")
	}
	if err := b.begin("a restore"); err != nil {
		return nil, err
	}
	defer b.end()
	res, err := restoreModBackup(file, modDirOf(g.Path), b.backupsDir(), b.now())
	if err != nil {
		return nil, err
	}
	b.logf("%s", res.Message)
	return okMsg{true, res.Message}, nil
}

func (b *bridge) updateLauncher() (interface{}, error) {
	ch := b.channel()
	if ch == nil || ch.Launcher == nil || update.Compare(ch.Launcher.Version, launcherVersion) <= 0 {
		return nil, errors.New("no launcher update available")
	}
	exe, err := b.exePath()
	if err != nil {
		return nil, err
	}
	if err := b.begin("the launcher update"); err != nil {
		return nil, err
	}
	defer b.end()
	if err := downloadComponent(ch.Launcher, newExePath(exe)); err != nil {
		return nil, err
	}
	if err := swapLauncherExe(exe, newExePath(exe)); err != nil {
		os.Remove(newExePath(exe))
		return nil, err
	}
	b.mu.Lock()
	b.restart = true
	b.mu.Unlock()
	b.logf("launcher updated to %s, restarting", ch.Launcher.Version)
	go func() {
		time.Sleep(800 * time.Millisecond)
		b.quit()
	}()
	return okMsg{true, "Launcher updated to " + ch.Launcher.Version + ". It restarts now."}, nil
}

func (b *bridge) wantsRestart() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.restart
}

// ---------------------------------------------------------------------------
// Tools
// ---------------------------------------------------------------------------

func (b *bridge) saveBackupsDir() string {
	return filepath.Join(b.documents(), "SB COOP", "Save backups")
}

func (b *bridge) logSources(g gameInstall) []logSource {
	var src []logSource
	if g.Path != "" {
		md := modDirOf(g.Path)
		for _, n := range []string{"research_log_A.txt", "research_log_B.txt", "relais_log_A.txt", "relais_log_B.txt"} {
			src = append(src, logSource{n, filepath.Join(md, n)})
		}
		src = append(src, logSource{"UE4SS.log", filepath.Join(ue4ssDirOf(g.Path), "UE4SS.log")})
	}
	src = append(src, logSource{"launcher.log", filepath.Join(b.dataDir, "launcher.log")})
	return src
}

func (b *bridge) toolsView() map[string]interface{} {
	last, n := lastSaveBackup(b.saveBackupsDir())
	text := "No backup yet."
	if last != "" {
		text = fmt.Sprintf("Last backup: %s, %d file(s)", last, n)
	}
	var files []string
	for _, s := range b.logSources(b.game()) {
		files = append(files, s.name)
	}
	return map[string]interface{}{"lastSaveBackup": text, "logFiles": files}
}

func (b *bridge) backupSaves() (interface{}, error) {
	dest, n, err := backupSaves(savesDir(), b.saveBackupsDir(), b.now())
	if err != nil {
		return nil, err
	}
	b.logf("saves backed up: %d file(s) to %s", n, dest)
	return okMsg{true, fmt.Sprintf("%d save file(s) copied to %s", n, dest)}, nil
}

func (b *bridge) exportLogs() (interface{}, error) {
	g := b.game()
	ue, mod := ueMissing, "not installed"
	if g.Path != "" {
		ue = ue4ssStatus(win64Of(g.Path))
		if isModDir(modDirOf(g.Path)) {
			mod = modVersionIn(modDirOf(g.Path))
		}
	}
	info := fmt.Sprintf("SB COOP launcher %s\nSystem: %s/%s\nGame: %s %s\nUE4SS: %s %s\nMod: %s\nExported: %s\n",
		launcherVersion, runtime.GOOS, runtime.GOARCH, g.Store, g.Path, ue.State, ue.Version, mod, b.now().Format(time.RFC3339))
	dest := filepath.Join(b.downloads(), "sbcoop-logs-"+b.now().Format("2006-01-02-150405")+".zip")
	n, err := exportLogs(dest, b.logSources(g), info)
	if err != nil {
		return nil, fmt.Errorf("export failed: %v", err)
	}
	return okMsg{true, fmt.Sprintf("%d log file(s) saved to %s", n, dest)}, nil
}

func (b *bridge) openFolder(name string) (interface{}, error) {
	g := b.game()
	var p string
	switch name {
	case "game":
		p = g.Path
	case "mod":
		if g.Path != "" {
			p = modDirOf(g.Path)
		}
	case "saves":
		p = savesDir()
	case "crashes":
		p = crashesDir()
	case "launcher":
		p = b.dataDir
	case "saveBackups":
		p = b.saveBackupsDir()
		os.MkdirAll(p, 0o755)
	default:
		return nil, errors.New("unknown folder")
	}
	if p == "" || !dirExists(p) {
		return nil, errors.New("this folder does not exist yet")
	}
	if err := b.openPath(p); err != nil {
		return nil, err
	}
	return okMsg{true, ""}, nil
}

// ---------------------------------------------------------------------------
// About
// ---------------------------------------------------------------------------

func (b *bridge) about() map[string]interface{} {
	g := b.game()
	mod := "not installed"
	if g.Path != "" && isModDir(modDirOf(g.Path)) {
		mod = modVersionIn(modDirOf(g.Path)) + " installed"
	}
	if ch := b.channel(); ch != nil && ch.Mod != nil {
		mod += ", " + ch.Mod.Version + " available"
	}
	return map[string]interface{}{
		"versions": [][]string{
			{"Launcher", launcherVersion},
			{"Mod", mod},
			{"Network protocol", "SBC1, also works with the old standalone relay (sbcoop-relais 0.1.0 to 0.3.0)"},
			{"UE4SS", requiredUE4SS + " required"},
			{"WebView2 runtime", platformWebView2Version()},
		},
		"licenses": [][]string{
			{"SB COOP", "GNU GPL v3.0"},
			{"Go", "BSD 3-Clause"},
			{"go-webview2", "MIT"},
			{"go-winloader", "ISC"},
			{"golang.org/x/sys", "BSD 3-Clause"},
			{"UE4SS", "MIT"},
			{"Exo 2, JetBrains Mono", "SIL Open Font License 1.1"},
		},
		"repo": "https://github.com/SBCOOPDEV/SBCOOP",
	}
}
