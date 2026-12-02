package main

// Tests of the launcher features with fake folders: game detection (Steam,
// Epic), mod install and way back, UE4SS install, self-update, tools, notes,
// and the bridge used by the interface.

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sbcoop/launcher/internal/update"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Fake game install: <dir>/fnaf9/Binaries/Win64/<exe>
func fakeGame(t *testing.T, dir, exe string) string {
	writeFile(t, filepath.Join(win64Of(dir), exe), "exe")
	writeFile(t, filepath.Join(dir, gameExeName), "launcher exe")
	return dir
}

func makeZip(t *testing.T, p string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	zw.Close()
	writeFile(t, p, buf.String())
}

func luaWithVersion(v string) string {
	return "-- SB COOP\nlocal MOD_VERSION = \"" + v + "\"\nprint(1)\n"
}

// ---------------------------------------------------------------------------
// Detection
// ---------------------------------------------------------------------------

func TestParseLibraryFolders(t *testing.T) {
	recent := `"libraryfolders"
{
	"0"
	{
		"path"		"C:\\Program Files (x86)\\Steam"
		"label"		""
	}
	"1"
	{
		"path"		"D:\\SteamLibrary"
	}
}`
	got := parseLibraryFolders(recent)
	if len(got) != 2 || got[0] != `C:\Program Files (x86)\Steam` || got[1] != `D:\SteamLibrary` {
		t.Fatalf("recent format: %q", got)
	}
	old := "\"LibraryFolders\"\n{\n\t\"TimeNextStatsReport\"\t\t\"1234\"\n\t\"1\"\t\t\"E:\\\\Games\\\\Steam\"\n}"
	if got := parseLibraryFolders(old); len(got) != 1 || got[0] != `E:\Games\Steam` {
		t.Fatalf("old format: %q", got)
	}
}

func TestDetectGamesWithFakeFolders(t *testing.T) {
	root := t.TempDir()
	steam := filepath.Join(root, "Steam")
	lib2 := filepath.Join(root, "SteamLibrary")
	os.MkdirAll(filepath.Join(steam, "steamapps"), 0o755)
	vdf := "\"libraryfolders\"\n{\n\t\"0\"\n\t{\n\t\t\"path\"\t\t\"" + strings.ReplaceAll(steam, `\`, `\\`) +
		"\"\n\t}\n\t\"1\"\n\t{\n\t\t\"path\"\t\t\"" + strings.ReplaceAll(lib2, `\`, `\\`) + "\"\n\t}\n}\n"
	writeFile(t, filepath.Join(steam, "steamapps", "libraryfolders.vdf"), vdf)
	steamGame := fakeGame(t, filepath.Join(lib2, "steamapps", "common", "Quarters"), shippingExeName)
	// a Steam folder named Quarters without the game: ignored
	os.MkdirAll(filepath.Join(steam, "steamapps", "common", "Quarters", "fnaf9"), 0o755)

	epicDir := filepath.Join(root, "Manifests")
	epicGame := fakeGame(t, filepath.Join(root, "Epic", "SecurityBreach"), "fnaf9-Win64-Shipping.exe")
	item, _ := json.Marshal(map[string]interface{}{
		"InstallLocation": epicGame, "AppName": "AppX", "CatalogNamespace": "ns1", "CatalogItemId": "item2",
		"DisplayName": "Five Nights at Freddy's: Security Breach",
	})
	writeFile(t, filepath.Join(epicDir, "A1.item"), string(item))
	incomplete, _ := json.Marshal(map[string]interface{}{"InstallLocation": epicGame, "bIsIncompleteInstall": true})
	writeFile(t, filepath.Join(epicDir, "B2.item"), string(incomplete))
	other, _ := json.Marshal(map[string]interface{}{"InstallLocation": filepath.Join(root, "OtherGame"), "AppName": "Other"})
	writeFile(t, filepath.Join(epicDir, "C3.item"), string(other))
	writeFile(t, filepath.Join(epicDir, "D4.item"), "{not json")

	found := detectGames(detectEnv{steamRoots: []string{steam, "", filepath.Join(root, "missing")}, epicManifests: epicDir})
	if len(found) != 2 {
		t.Fatalf("found %d installs: %+v", len(found), found)
	}
	if found[0].Store != "Steam" || !samePath(found[0].Path, steamGame) {
		t.Fatalf("Steam: %+v", found[0])
	}
	if found[1].Store != "Epic Games" || !samePath(found[1].Path, epicGame) ||
		found[1].EpicURI != "com.epicgames.launcher://apps/ns1%3Aitem2%3AAppX?action=launch&silent=true" {
		t.Fatalf("Epic: %+v", found[1])
	}
	// the same Steam library listed twice: still one install
	again := detectGames(detectEnv{steamRoots: []string{steam, lib2}})
	if len(again) != 1 {
		t.Fatalf("duplicate: %+v", again)
	}
	// saved folder first, otherwise the first found
	if g := pickGame(epicGame, found); g.Store != "Epic Games" {
		t.Fatalf("saved Epic folder: %+v", g)
	}
	if g := pickGame(filepath.Join(root, "gone"), found); g.Store != "Steam" {
		t.Fatalf("invalid saved folder: %+v", g)
	}
	if g := pickGame("", nil); g.Path != "" {
		t.Fatalf("nothing found: %+v", g)
	}
	// a folder inside the game is brought back to the game folder
	if got := normalizeGameDir(win64Of(steamGame)); !samePath(got, steamGame) {
		t.Fatalf("normalize: %q", got)
	}
	if got := normalizeGameDir(root); got != "" {
		t.Fatalf("normalize outside a game: %q", got)
	}
	if g := describeGameDir(steamGame, nil); g.Store != "Steam" {
		t.Fatalf("describe: %+v", g)
	}
}

func TestEpicURIWithoutCatalog(t *testing.T) {
	if u := epicLaunchURI(epicItem{AppName: "Game One"}); u != "com.epicgames.launcher://apps/Game%20One?action=launch&silent=true" {
		t.Fatal(u)
	}
	if u := epicLaunchURI(epicItem{}); u != "" {
		t.Fatal(u)
	}
}

// ---------------------------------------------------------------------------
// Mod install and way back
// ---------------------------------------------------------------------------

func TestModVersionFromLua(t *testing.T) {
	if v := modVersionFromLua([]byte(luaWithVersion("0.8.0"))); v != "0.8.0" {
		t.Fatal(v)
	}
	if v := modVersionFromLua([]byte("MOD_VERSION = 1")); v != "" {
		t.Fatal(v)
	}
}

func oldMod(t *testing.T, md string) {
	writeFile(t, filepath.Join(md, "Scripts", "main.lua"), luaWithVersion("0.7.0"))
	writeFile(t, filepath.Join(md, "enabled.txt"), "")
	writeFile(t, filepath.Join(md, "sbcoop-relais.exe"), "old relay")
	writeFile(t, filepath.Join(md, "research_log_A.txt"), "my log")
	writeFile(t, filepath.Join(md, "relais_config.txt"), "mode=heberger")
	writeFile(t, filepath.Join(md, "relais_A.txt"), "beat")
}

func zipNames(t *testing.T, p string) []string {
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var out []string
	for _, f := range zr.File {
		out = append(out, f.Name)
	}
	return out
}

func TestInstallModAndRollback(t *testing.T) {
	root := t.TempDir()
	md := filepath.Join(root, "Mods", modFolderName)
	backups := filepath.Join(root, "backups")
	oldMod(t, md)
	pkg := filepath.Join(root, "sb-coop-mod-0.8.0.zip")
	makeZip(t, pkg, map[string]string{
		"LISEZMOI.md":                         "read me",
		"SBCOOP/Scripts/main.lua":     luaWithVersion("0.8.0"),
		"SBCOOP/enabled.txt":          "",
		"SBCOOP/watchlist.txt":        "x",
		"SBCOOP/research_log_A.txt":   "must not overwrite my log",
		"SBCOOP/":                     "",
		"SBCOOP/Scripts/lib/util.lua": "--",
	})
	t1 := time.Date(2026, 12, 2, 19, 0, 0, 0, time.Local)
	res, err := installModZip(pkg, md, backups, t1)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "0.8.0" || res.Backup != "mod-0.7.0-20261202-190000.zip" || modVersionIn(md) != "0.8.0" {
		t.Fatalf("install: %+v, installed %s", res, modVersionIn(md))
	}
	if fileExists(filepath.Join(md, "sbcoop-relais.exe")) || fileExists(filepath.Join(md, "LISEZMOI.md")) {
		t.Fatal("old file kept or file outside the mod folder installed")
	}
	if b, _ := os.ReadFile(filepath.Join(md, "research_log_A.txt")); string(b) != "my log" {
		t.Fatalf("log changed: %q", b)
	}
	for _, f := range []string{"relais_config.txt", "relais_A.txt", "watchlist.txt", "Scripts/lib/util.lua"} {
		if !fileExists(filepath.Join(md, filepath.FromSlash(f))) {
			t.Fatalf("%s missing", f)
		}
	}
	names := strings.Join(zipNames(t, filepath.Join(backups, res.Backup)), ",")
	if !strings.Contains(names, "Scripts/main.lua") || !strings.Contains(names, "sbcoop-relais.exe") ||
		strings.Contains(names, "research_log") || strings.Contains(names, "relais_config") {
		t.Fatalf("backup content: %s", names)
	}

	// way back: 0.7.0 again, the 0.8.0 just installed is backed up
	t2 := t1.Add(time.Hour)
	res2, err := restoreModBackup(res.Backup, md, backups, t2)
	if err != nil {
		t.Fatal(err)
	}
	if modVersionIn(md) != "0.7.0" || !fileExists(filepath.Join(md, "sbcoop-relais.exe")) || fileExists(filepath.Join(md, "watchlist.txt")) {
		t.Fatalf("restore: installed %s", modVersionIn(md))
	}
	if b, _ := os.ReadFile(filepath.Join(md, "research_log_A.txt")); string(b) != "my log" {
		t.Fatal("log lost during restore")
	}
	list := listBackups(backups)
	if len(list) != 2 || list[0].Version != "0.8.0" || list[1].Version != "0.7.0" || res2.Backup != list[0].File {
		t.Fatalf("backups: %+v", list)
	}
	if _, err := restoreModBackup("../evil.zip", md, backups, t2); err == nil {
		t.Fatal("unsafe backup name accepted")
	}
}

func TestInstallModFailurePutsBackThePreviousVersion(t *testing.T) {
	root := t.TempDir()
	md := filepath.Join(root, modFolderName)
	backups := filepath.Join(root, "backups")
	oldMod(t, md)
	// main.lua is a file, then a folder: the extraction fails half way
	bad := filepath.Join(root, "bad.zip")
	makeZip(t, bad, map[string]string{
		"SBCOOP/Scripts/main.lua":          luaWithVersion("0.9.0"),
		"SBCOOP/Scripts/main.lua/oops.lua": "x",
	})
	_, err := installModZip(bad, md, backups, time.Now())
	if err == nil || !strings.Contains(err.Error(), "previous version was put back") {
		t.Fatalf("error: %v", err)
	}
	if modVersionIn(md) != "0.7.0" || !fileExists(filepath.Join(md, "sbcoop-relais.exe")) {
		t.Fatalf("not put back: %s", modVersionIn(md))
	}
}

func TestZipChecks(t *testing.T) {
	root := t.TempDir()
	md := filepath.Join(root, modFolderName)
	oldMod(t, md)
	for name, files := range map[string]map[string]string{
		"slip":     {"../../Scripts/main.lua": "x"},
		"absolute": {"/etc/Scripts/main.lua": "x"},
		"drive":    {"C:/Scripts/main.lua": "x"},
		"nomod":    {"readme.txt": "x"},
	} {
		p := filepath.Join(root, name+".zip")
		makeZip(t, p, files)
		if _, err := installModZip(p, md, filepath.Join(root, "b"), time.Now()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	writeFile(t, filepath.Join(root, "notzip.zip"), "hello")
	if _, err := installModZip(filepath.Join(root, "notzip.zip"), md, filepath.Join(root, "b"), time.Now()); err == nil {
		t.Error("not a zip: accepted")
	}
	if modVersionIn(md) != "0.7.0" {
		t.Fatal("a refused zip changed the mod")
	}
	for _, s := range []string{"a/../../b", "..", "/x", `C:\x`, ""} {
		if safeZipPath(s) != "" {
			t.Errorf("safeZipPath(%q) accepted", s)
		}
	}
}

func TestBackupsArePruned(t *testing.T) {
	root := t.TempDir()
	md := filepath.Join(root, modFolderName)
	oldMod(t, md)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
	for i := 0; i < keepBackups+3; i++ {
		if _, err := backupMod(md, filepath.Join(root, "b"), t0.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	list := listBackups(filepath.Join(root, "b"))
	if len(list) != keepBackups || !strings.HasSuffix(list[0].File, "-20260101-001200.zip") {
		t.Fatalf("%d backups, newest %s", len(list), list[0].File)
	}
}

func TestUE4SSInstallAndStatus(t *testing.T) {
	game := fakeGame(t, t.TempDir(), shippingExeName)
	w := win64Of(game)
	if s := ue4ssStatus(w); s.State != "missing" {
		t.Fatalf("before: %+v", s)
	}
	writeFile(t, filepath.Join(w, "ue4ss", "UE4SS-settings.ini"), "GuiConsoleEnabled=1")
	writeFile(t, filepath.Join(w, "ue4ss", "Mods", "OtherMod", "x.lua"), "other")
	pkg := filepath.Join(t.TempDir(), "UE4SS_v4.0.0.zip")
	makeZip(t, pkg, map[string]string{
		"dwmapi.dll": "proxy", "ue4ss/UE4SS.dll": "core", "ue4ss/UE4SS-settings.ini": "GuiConsoleEnabled=0",
		"ue4ss/Mods/mods.txt": "list", "ue4ss/Mods/Keybinds/Scripts/main.lua": "--",
	})
	if err := installUE4SSZip(pkg, w); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(w, "ue4ss", "UE4SS-settings.ini")); string(b) != "GuiConsoleEnabled=1" {
		t.Fatalf("settings overwritten: %q", b)
	}
	if !fileExists(filepath.Join(w, "dwmapi.dll")) || !fileExists(filepath.Join(w, "ue4ss", "Mods", "OtherMod", "x.lua")) {
		t.Fatal("files missing after install")
	}
	if s := ue4ssStatus(w); s.State != "other" { // not the real UE4SS.dll of 4.0.0
		t.Fatalf("after: %+v", s)
	}
	old := fakeGame(t, t.TempDir(), shippingExeName)
	writeFile(t, filepath.Join(win64Of(old), "UE4SS.dll"), "v3")
	if s := ue4ssStatus(win64Of(old)); s.State != "old" {
		t.Fatalf("old layout: %+v", s)
	}
	notUE := filepath.Join(t.TempDir(), "x.zip")
	makeZip(t, notUE, map[string]string{"readme.txt": "x"})
	if err := installUE4SSZip(notUE, w); err == nil {
		t.Fatal("non-UE4SS zip accepted")
	}
}

// ---------------------------------------------------------------------------
// Self-update
// ---------------------------------------------------------------------------

func TestSelfUpdateSwap(t *testing.T) {
	d := t.TempDir()
	exe := filepath.Join(d, "sbcoop-launcher.exe")
	writeFile(t, exe, "v0.0.1")
	if err := swapLauncherExe(exe, newExePath(exe)); err == nil {
		t.Fatal("swap without new file")
	}
	if b, _ := os.ReadFile(exe); string(b) != "v0.0.1" {
		t.Fatal("exe changed by a failed swap")
	}
	writeFile(t, newExePath(exe), "v0.5.0")
	if err := swapLauncherExe(exe, newExePath(exe)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "v0.5.0" {
		t.Fatalf("exe: %q", b)
	}
	if b, _ := os.ReadFile(oldExePath(exe)); string(b) != "v0.0.1" {
		t.Fatalf("old exe: %q", b)
	}
	// next start: the old exe is deleted
	cleanupAfterUpdate(exe, time.Second)
	if fileExists(oldExePath(exe)) || !fileExists(exe) {
		t.Fatal("cleanup")
	}
	cleanupAfterUpdate(exe, time.Second) // nothing to do: no error, no wait
}

// ---------------------------------------------------------------------------
// Bridge (what the interface calls)
// ---------------------------------------------------------------------------

type testEnv struct {
	b       *bridge
	game    string
	data    string
	opened  []string
	started int
	quitted atomic.Bool
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	root := t.TempDir()
	e := &testEnv{game: fakeGame(t, filepath.Join(root, "steamapps", "common", "Quarters"), shippingExeName), data: filepath.Join(root, "data")}
	t.Setenv("SBCOOP_LOCALAPPDATA", filepath.Join(root, "local"))
	e.b = newBridge(e.data)
	e.b.detect = func() []gameInstall { return []gameInstall{{Store: "Steam", Path: e.game}} }
	e.b.openURL = func(u string) error { e.opened = append(e.opened, u); return nil }
	e.b.openPath = func(p string) error { e.opened = append(e.opened, p); return nil }
	e.b.startGame = func(g gameInstall) error { e.started++; return nil }
	e.b.gameRunning = func() bool { return false }
	e.b.documents = func() string { return filepath.Join(root, "Documents") }
	e.b.downloads = func() string { return filepath.Join(root, "Downloads") }
	e.b.quit = func() { e.quitted.Store(true) }
	e.b.notes.fetch = func() ([]ghRelease, error) { return nil, os.ErrNotExist }
	t.Cleanup(e.b.shutdown)
	return e
}

func (e *testEnv) call(t *testing.T, method string, args interface{}) map[string]interface{} {
	t.Helper()
	raw, _ := json.Marshal(args)
	res, err := e.b.call(method, raw)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	data, _ := json.Marshal(res) // what the page receives
	var out map[string]interface{}
	json.Unmarshal(data, &out)
	return out
}

func (e *testEnv) callErr(method string, args interface{}) error {
	raw, _ := json.Marshal(args)
	_, err := e.b.call(method, raw)
	return err
}

// Every method used by ui/app.js exists in the bridge.
func TestEveryInterfaceCallExists(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("ui", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, m := range regexp.MustCompile(`call\("([A-Za-z]+)"`).FindAllSubmatch(src, -1) {
		names[string(m[1])] = true
	}
	if len(names) < 15 {
		t.Fatalf("only %d calls found in app.js", len(names))
	}
	e := newTestEnv(t)
	for n := range names {
		if _, err := e.b.call(n, json.RawMessage("null")); err != nil && strings.Contains(err.Error(), "unknown method") {
			t.Errorf("app.js calls %q, missing in the bridge", n)
		}
	}
}

func TestBridgeHomeSettingsAndLinks(t *testing.T) {
	e := newTestEnv(t)
	o := e.call(t, "overview", nil)
	if o["game"].(map[string]interface{})["store"] != "Steam" || o["mod"].(map[string]interface{})["state"] != "missing" ||
		o["news"].(map[string]interface{})["source"] != "builtin" {
		t.Fatalf("overview: %v", o)
	}
	if r := e.call(t, "play", nil); r["ok"] != true || e.started != 1 {
		t.Fatalf("play: %v", r)
	}
	e.call(t, "settingsSet", map[string]interface{}{"channel": "beta", "autoCheck": false,
		"relay": map[string]interface{}{"mode": "join", "ip": "26.1.2.3", "port": 7778, "password": "pass", "name": "Max", "copy": "B", "ghosts": 2}})
	s := loadAppSettings(e.data)
	if s.Channel != "beta" || s.AutoCheck || s.Relay.Mode != "join" || s.Relay.Copy != "B" || s.Relay.Port != 7778 {
		t.Fatalf("saved settings: %+v", s)
	}
	if err := e.callErr("setGameDir", map[string]string{"path": t.TempDir()}); err == nil {
		t.Fatal("folder without the game accepted")
	}
	if r := e.call(t, "setGameDir", map[string]string{"path": win64Of(e.game)}); r["path"] != e.game {
		t.Fatalf("setGameDir: %v", r)
	}
	e.call(t, "openLink", map[string]string{"id": "discord"})
	if len(e.opened) != 1 || e.opened[0] != "https://discord.gg/Pc4rgRvV3r" {
		t.Fatalf("opened: %v", e.opened)
	}
	if err := e.callErr("openLink", map[string]string{"id": "https://evil.example"}); err == nil {
		t.Fatal("unknown link opened")
	}
	if err := e.callErr("nope", nil); err == nil || !strings.Contains(err.Error(), "unknown method") {
		t.Fatal(err)
	}
}

func TestBridgeInstallFromZipThenRelay(t *testing.T) {
	e := newTestEnv(t)
	if err := e.callErr("relayStart", relaySettings{Mode: "solo", Ghosts: 2, Copy: "A"}); err == nil ||
		!strings.Contains(err.Error(), "install the SB COOP mod first") {
		t.Fatalf("relay without mod: %v", err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("SBCOOP/Scripts/main.lua")
	w.Write([]byte(luaWithVersion("0.8.0")))
	zw.Close()
	data := base64.StdEncoding.EncodeToString(buf.Bytes())
	e.b.gameRunning = func() bool { return true }
	if err := e.callErr("installFromZip", map[string]string{"kind": "mod", "data": data}); err == nil || !strings.Contains(err.Error(), "close the game") {
		t.Fatalf("install while the game runs: %v", err)
	}
	e.b.gameRunning = func() bool { return false }
	if r := e.call(t, "installFromZip", map[string]string{"kind": "mod", "data": data}); r["ok"] != true {
		t.Fatalf("install: %v", r)
	}
	if v := modVersionIn(modDirOf(e.game)); v != "0.8.0" {
		t.Fatal(v)
	}
	st := e.call(t, "installStatus", nil)
	if n := len(st["items"].([]interface{})); n != 4 {
		t.Fatalf("items: %d", n)
	}

	// solo test through the bridge
	if r := e.call(t, "relayStart", relaySettings{Mode: "solo", Ghosts: 2, Copy: "A", Name: "Max"}); r["ok"] != true {
		t.Fatalf("relayStart: %v", r)
	}
	if err := e.callErr("relayStart", relaySettings{Mode: "solo", Ghosts: 2}); err == nil {
		t.Fatal("second relay started")
	}
	waitFor(t, "solo running", 2*time.Second, func() bool {
		s := e.call(t, "relayStatus", nil)
		return s["running"] == true && s["title"] == "Solo test running"
	})
	pt := e.call(t, "portTest", map[string]int{"port": 17794})
	if lines := pt["lines"].([]interface{}); !strings.Contains(lines[0].(map[string]interface{})["text"].(string), "free") {
		t.Fatalf("port test: %v", pt)
	}
	e.call(t, "relayStop", nil)
	if s := e.call(t, "relayStatus", nil); s["running"] != false {
		t.Fatalf("after stop: %v", s)
	}
	if loadAppSettings(e.data).Relay.Mode != "solo" {
		t.Fatal("relay settings not saved")
	}
}

func TestBridgeToolsSavesAndLogs(t *testing.T) {
	e := newTestEnv(t)
	if err := e.callErr("backupSaves", nil); err == nil {
		t.Fatal("backup without saves folder")
	}
	writeFile(t, filepath.Join(savesDir(), "SaveGameSlot1.sav"), "save1")
	writeFile(t, filepath.Join(savesDir(), "SaveGameSlot2.sav"), "save2")
	if r := e.call(t, "backupSaves", nil); r["ok"] != true || !strings.Contains(r["message"].(string), "2 save file(s)") {
		t.Fatalf("backupSaves: %v", r)
	}
	if v := e.call(t, "tools", nil); !strings.Contains(v["lastSaveBackup"].(string), "2 file(s)") {
		t.Fatalf("tools: %v", v)
	}
	writeFile(t, filepath.Join(modDirOf(e.game), "research_log_A.txt"), "mod log")
	writeFile(t, filepath.Join(ue4ssDirOf(e.game), "UE4SS.log"), "ue log")
	r := e.call(t, "exportLogs", nil)
	m := regexp.MustCompile(`saved to (.+\.zip)$`).FindStringSubmatch(r["message"].(string))
	if m == nil {
		t.Fatalf("exportLogs: %v", r)
	}
	names := strings.Join(zipNames(t, m[1]), ",")
	for _, want := range []string{"research_log_A.txt", "UE4SS.log", "launcher.log", "info.txt"} {
		if !strings.Contains(names, want) {
			t.Fatalf("zip without %s: %s", want, names)
		}
	}
	e.call(t, "openFolder", map[string]string{"name": "mod"})
	if err := e.callErr("openFolder", map[string]string{"name": `C:\Windows`}); err == nil {
		t.Fatal("unknown folder opened")
	}
}

// Signed update list -> mod install -> launcher self-update, with a test key
// and downloads replaced by local files.
func TestBridgeSignedUpdates(t *testing.T) {
	e := newTestEnv(t)
	pubText, privText, _ := update.GenerateKey()
	pub, _ := update.ParsePublicKey(pubText)
	priv, _ := update.ParsePrivateKey(privText)
	e.b.pubKey = pub

	root := t.TempDir()
	modZip := filepath.Join(root, "mod.zip")
	makeZip(t, modZip, map[string]string{"SBCOOP/Scripts/main.lua": luaWithVersion("0.9.0")})
	newExe := filepath.Join(root, "new.exe")
	writeFile(t, newExe, "launcher 9.9.9")
	comp := func(p, v, name string) *update.Component {
		sum, size, _ := update.FileSHA256(p)
		return &update.Component{Version: v, URL: "https://github.com/SBCOOPDEV/SBCOOP/releases/download/v9/" + name, SHA256: sum, Size: size}
	}
	m := update.Manifest{Format: 1, Project: "SBCOOP", Channels: map[string]*update.Channel{
		"stable": {Mod: comp(modZip, "0.9.0", "mod.zip"), Launcher: comp(newExe, "9.9.9", "sbcoop-launcher.exe"), MinLauncher: "0.0.1"},
	}}
	data, _ := json.Marshal(m)
	sig := update.Sign(data, priv)

	oldFetch, oldDL := fetchManifest, downloadComponent
	defer func() { fetchManifest, downloadComponent = oldFetch, oldDL }()
	fetchManifest = func(k ed25519.PublicKey) (*update.Manifest, error) { return update.Verify(data, []byte(sig), k) }
	files := map[string]string{"mod.zip": modZip, "sbcoop-launcher.exe": newExe}
	downloadComponent = func(c *update.Component, dest string) error {
		src := files[filepath.Base(c.URL)]
		b, _ := os.ReadFile(src)
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != c.SHA256 {
			t.Fatalf("checksum of %s", src)
		}
		return os.WriteFile(dest, b, 0o644)
	}

	if err := e.callErr("installMod", nil); err == nil {
		t.Fatal("install before the update check")
	}
	if r := e.call(t, "checkUpdates", nil); r["ok"] != true {
		t.Fatalf("checkUpdates: %v", r)
	}
	o := e.call(t, "overview", nil)
	if o["launcher"].(map[string]interface{})["update"] != "9.9.9" || o["mod"].(map[string]interface{})["available"] != "0.9.0" {
		t.Fatalf("overview after check: %v", o)
	}
	if r := e.call(t, "installMod", nil); r["ok"] != true || modVersionIn(modDirOf(e.game)) != "0.9.0" {
		t.Fatalf("installMod: %v", r)
	}

	exe := filepath.Join(root, "sbcoop-launcher.exe")
	writeFile(t, exe, "launcher 0.0.1")
	e.b.exePath = func() (string, error) { return exe, nil }
	if r := e.call(t, "updateLauncher", nil); r["ok"] != true {
		t.Fatalf("updateLauncher: %v", r)
	}
	if b, _ := os.ReadFile(exe); string(b) != "launcher 9.9.9" || !e.b.wantsRestart() {
		t.Fatalf("launcher not replaced: %q", b)
	}
	waitFor(t, "window closed for the restart", 2*time.Second, func() bool { return e.quitted.Load() })

	// a manifest signed by another key is refused
	otherPub, _, _ := update.GenerateKey()
	k2, _ := update.ParsePublicKey(otherPub)
	e.b.pubKey = k2
	if err := e.callErr("checkUpdates", nil); err == nil || !strings.Contains(err.Error(), "signature is wrong") {
		t.Fatalf("other key: %v", err)
	}
}

func TestNotesNews(t *testing.T) {
	s := newNotesStore(t.TempDir())
	if n := s.news("stable"); n.Source != "builtin" || !strings.Contains(n.Markdown, "0.0.1") {
		t.Fatalf("builtin: %+v", n)
	}
	s.fetch = func() ([]ghRelease, error) {
		return []ghRelease{
			{TagName: "v0.9.0-beta.1", Name: "Beta", Body: "beta notes", Prerelease: true, HTMLURL: "https://github.com/SBCOOPDEV/SBCOOP/releases/tag/v0.9.0-beta.1"},
			{TagName: "v0.8.1", Name: "", Body: "stable notes", PublishedAt: "2026-12-10T10:00:00Z", HTMLURL: "https://evil.example/x"},
		}, nil
	}
	s.refresh(0, true)
	if n := s.news("stable"); n.Version != "v0.8.1" || n.Title != "v0.8.1" || n.Markdown != "stable notes" || n.URL != releasesPage || n.Date == "" {
		t.Fatalf("stable: %+v", n)
	}
	if n := s.news("beta"); n.Markdown != "beta notes" || !strings.HasPrefix(n.URL, releasesPage) {
		t.Fatalf("beta: %+v", n)
	}
	// kept on disk for the next start
	s2 := newNotesStore(filepath.Dir(filepath.Dir(s.path)))
	if n := s2.news("stable"); n.Markdown != "stable notes" {
		t.Fatalf("cache: %+v", n)
	}
}

func TestPortAndConnectionTests(t *testing.T) {
	d := modDir(t)
	h := launch(t, config{host: true, port: 17795, password: "secret", dir: d})
	defer h.halt(t)
	if ok, msg := testConnection("127.0.0.1", 17795, 2*time.Second); !ok {
		t.Fatalf("connection test: %s", msg)
	}
	if ok, _ := testConnection("127.0.0.1", 17796, 600*time.Millisecond); ok {
		t.Fatal("answer from a closed port")
	}
	if ok, _ := testConnection("", 17795, time.Second); ok {
		t.Fatal("empty address")
	}
	lines := portTest(17795, 0, []string{"26.1.2.3", "192.168.1.20"})
	if lines[0].State != "bad" || !strings.Contains(lines[1].Text, "26.1.2.3") || !strings.Contains(lines[2].Text, "192.168.1.20") {
		t.Fatalf("port in use: %+v", lines)
	}
	if lines := portTest(17795, 17795, nil); lines[0].State != "ok" {
		t.Fatalf("relay port: %+v", lines)
	}
	if lines := portTest(80, 0, nil); lines[0].State != "bad" {
		t.Fatalf("port 80: %+v", lines)
	}
}

func TestSettingsCleanAndRoundTrip(t *testing.T) {
	d := t.TempDir()
	s := loadAppSettings(d)
	if s.Channel != "stable" || !s.AutoCheck || s.Relay.Port != 7777 || s.Relay.Copy != "A" || s.Relay.Ghosts != 3 || s.Relay.Name == "" {
		t.Fatalf("defaults: %+v", s)
	}
	s.Relay = relaySettings{Mode: "weird", Port: 80, Copy: "Z", Ghosts: 9, Name: "Léo", Password: "a=b c"}
	s.Channel = "nightly"
	if err := saveAppSettings(d, s); err != nil {
		t.Fatal(err)
	}
	out := loadAppSettings(d)
	if out.Channel != "stable" || out.Relay.Mode != "host" || out.Relay.Port != 7777 || out.Relay.Copy != "A" ||
		out.Relay.Ghosts != 3 || out.Relay.Name == "Léo" || out.Relay.Password != "a=b c" {
		t.Fatalf("cleaned: %+v", out)
	}
}

func TestConsoleFlags(t *testing.T) {
	o, _, err := parseFlags([]string{"-heberger", "-mdp", "secret", "-exemplaire", "B", "-fantomes", "0", "-nom", "Max"})
	if err != nil || !o.host || o.password != "secret" || o.inst != "B" || o.name != "Max" {
		t.Fatalf("French options: %+v %v", o, err)
	}
	o, _, err = parseFlags([]string{"-join", "26.1.2.3", "-password", "pw12", "-copy", "A", "-port", "7778"})
	if err != nil || o.join != "26.1.2.3" || o.port != 7778 || o.password != "pw12" {
		t.Fatalf("English options: %+v %v", o, err)
	}
}

// The update key of SBCOOPDEV is built into the launcher.
func TestEmbeddedUpdateKey(t *testing.T) {
	k, err := update.ParsePublicKey(embeddedUpdateKey)
	if err != nil || len(k) != 32 {
		t.Fatalf("embedded key: %v", err)
	}
	if b := newBridge(t.TempDir()); b.pubKey == nil {
		t.Fatal("the bridge did not load the key")
	} else {
		b.shutdown()
	}
}

func TestNoReleaseYetIsNotAnError(t *testing.T) {
	e := newTestEnv(t)
	e.b.pubKey, _ = update.ParsePublicKey(embeddedUpdateKey)
	old := fetchManifest
	defer func() { fetchManifest = old }()
	fetchManifest = func(ed25519.PublicKey) (*update.Manifest, error) { return nil, errNoRelease }
	e.callErr("checkUpdates", nil)
	items := e.call(t, "installStatus", nil)["items"].([]interface{})
	li := items[3].(map[string]interface{})
	if li["label"] != "No release yet" || li["state"] != "idle" {
		t.Fatalf("launcher row: %v", li)
	}
}

// The published mod is offered as soon as the installed one differs, older or
// newer: every player needs the same version.
func TestModOtherVersionOffered(t *testing.T) {
	e := newTestEnv(t)
	md := modDirOf(e.game)
	writeFile(t, filepath.Join(md, "Scripts", "main.lua"), luaWithVersion("0.8.0"))
	item := func() map[string]interface{} {
		for _, it := range e.call(t, "installStatus", nil)["items"].([]interface{}) {
			if m := it.(map[string]interface{}); m["id"] == "mod" {
				return m
			}
		}
		t.Fatal("no mod item")
		return nil
	}
	firstAction := func(m map[string]interface{}) string {
		return m["actions"].([]interface{})[0].(map[string]interface{})["label"].(string)
	}
	setMod := func(v string) {
		e.b.mu.Lock()
		e.b.manifest = &update.Manifest{Format: 1, Project: "SBCOOP", Channels: map[string]*update.Channel{
			"stable": {Mod: &update.Component{Version: v, URL: "https://github.com/SBCOOPDEV/SBCOOP/releases/download/v" + v + "/m.zip", SHA256: strings.Repeat("ab", 32), Size: 10}},
		}}
		e.b.mu.Unlock()
	}

	setMod("0.0.1") // published version older than the installed test build
	mod := e.call(t, "overview", nil)["mod"].(map[string]interface{})
	if mod["state"] != "update" || mod["newer"] != false {
		t.Fatalf("older published version: %v", mod)
	}
	if it := item(); it["label"] != "Different version" || firstAction(it) != "Install 0.0.1" {
		t.Fatalf("older published version, item: %v", it)
	}

	setMod("0.9.0")
	mod = e.call(t, "overview", nil)["mod"].(map[string]interface{})
	if mod["state"] != "update" || mod["newer"] != true {
		t.Fatalf("newer published version: %v", mod)
	}
	if it := item(); it["label"] != "Update available" || firstAction(it) != "Update to 0.9.0" {
		t.Fatalf("newer published version, item: %v", it)
	}

	setMod("0.8.0")
	if mod = e.call(t, "overview", nil)["mod"].(map[string]interface{}); mod["state"] != "ok" {
		t.Fatalf("same version: %v", mod)
	}
	if it := item(); it["label"] != "Up to date" {
		t.Fatalf("same version, item: %v", it)
	}
}

// Installing the mod moves away the folder of the test versions
// (Mods\SBCoopResearch) and its mods.txt line, so the game loads one mod only.
func TestInstallRemovesLegacyModFolder(t *testing.T) {
	root := t.TempDir()
	mods := filepath.Join(root, "ue4ss", "Mods")
	legacy := filepath.Join(mods, legacyModFolderName)
	writeFile(t, filepath.Join(legacy, "Scripts", "main.lua"), luaWithVersion("0.8.0"))
	writeFile(t, filepath.Join(legacy, "enabled.txt"), "")
	writeFile(t, filepath.Join(mods, "mods.txt"), "CheatManagerEnablerMod : 1\r\nSBCoopResearch : 1\r\nKeybinds : 1\r\n")
	pkg := filepath.Join(root, "sb-coop-mod-0.0.1.zip")
	makeZip(t, pkg, map[string]string{"SBCOOP/Scripts/main.lua": luaWithVersion("0.0.1"), "SBCOOP/enabled.txt": ""})
	md := filepath.Join(mods, modFolderName)
	backups := filepath.Join(root, "backups")
	res, err := installModZip(pkg, md, backups, time.Date(2026, 12, 3, 0, 10, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	if modVersionIn(md) != "0.0.1" || fileExists(legacy) {
		t.Fatalf("new folder %q, old folder still there: %v", modVersionIn(md), fileExists(legacy))
	}
	if !strings.Contains(res.Message, "old SBCoopResearch folder was backed up and removed") {
		t.Fatalf("message: %s", res.Message)
	}
	if b, _ := os.ReadFile(filepath.Join(mods, "mods.txt")); string(b) != "CheatManagerEnablerMod : 1\r\nKeybinds : 1\r\n" {
		t.Fatalf("mods.txt: %q", b)
	}
	list := listBackups(backups)
	if len(list) != 1 || list[0].Version != "0.8.0" {
		t.Fatalf("backup of the old folder: %+v", list)
	}
	// restoring that backup puts the old mod in the new folder, not back in the old one
	if _, err := restoreModBackup(list[0].File, md, backups, time.Date(2026, 12, 3, 0, 11, 0, 0, time.Local)); err != nil {
		t.Fatal(err)
	}
	if modVersionIn(md) != "0.8.0" || fileExists(legacy) {
		t.Fatalf("restore: %q in the new folder, old folder %v", modVersionIn(md), fileExists(legacy))
	}
	// a second install with no old folder says nothing about it
	res, err = installModZip(pkg, md, backups, time.Date(2026, 12, 3, 0, 12, 0, 0, time.Local))
	if err != nil || strings.Contains(res.Message, "SBCoopResearch") {
		t.Fatalf("second install: %v %s", err, res.Message)
	}
}
