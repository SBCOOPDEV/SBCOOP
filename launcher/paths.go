package main

// Folders used by the launcher. Game paths were checked on the developer's
// PC (Steam): <game>\fnaf9\Binaries\Win64\fnaf9-Win64-Shipping.exe, UE4SS in
// Win64 (dwmapi.dll + ue4ss\), mod in Win64\ue4ss\Mods\SBCOOP, saves in
// %LOCALAPPDATA%\fnaf9\Saved\SaveGames.

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	launcherVersion = "0.0.1"
	modFolderName   = "SBCOOP"
	// Folder name of the test versions before 0.0.1. Installing the mod moves
	// it away, so the game never loads two copies of the mod.
	legacyModFolderName = "SBCoopResearch"
	gameExeName         = "fnaf9.exe"
	shippingExeName     = "fnaf9-Win64-Shipping.exe"
)

// Data of the launcher: %LOCALAPPDATA%\SB COOP on Windows. SBCOOP_DATA
// replaces it (tests).
func appDataDir() string {
	if d := os.Getenv("SBCOOP_DATA"); d != "" {
		return d
	}
	base, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		base = exeDir()
	}
	return filepath.Join(base, "SB COOP")
}

// Local application data of Windows (where the game keeps its saves).
func localAppData() string {
	if d := os.Getenv("SBCOOP_LOCALAPPDATA"); d != "" {
		return d
	}
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return d
	}
	d, _ := os.UserCacheDir()
	return d
}

func win64Of(game string) string { return filepath.Join(game, "fnaf9", "Binaries", "Win64") }
func ue4ssDirOf(game string) string {
	return filepath.Join(win64Of(game), "ue4ss")
}
func modDirOf(game string) string {
	return filepath.Join(ue4ssDirOf(game), "Mods", modFolderName)
}
func savesDir() string   { return filepath.Join(localAppData(), "fnaf9", "Saved", "SaveGames") }
func crashesDir() string { return filepath.Join(localAppData(), "fnaf9", "Saved", "Crashes") }

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// A Security Breach install: <dir>\fnaf9\Binaries\Win64 with the game's
// Shipping executable in it.
func isGameDir(dir string) bool {
	if dir == "" {
		return false
	}
	w := win64Of(dir)
	if fileExists(filepath.Join(w, shippingExeName)) {
		return true
	}
	entries, err := os.ReadDir(w)
	if err != nil {
		return false
	}
	for _, e := range entries {
		n := strings.ToLower(e.Name())
		if !e.IsDir() && strings.HasPrefix(n, "fnaf9") && strings.HasSuffix(n, "-shipping.exe") {
			return true
		}
	}
	return false
}

func isModDir(dir string) bool { return fileExists(filepath.Join(dir, "Scripts", "main.lua")) }

// Accepts the game folder, or a folder inside it (fnaf9, Binaries, Win64...),
// and returns the game folder.
func normalizeGameDir(p string) string {
	p = filepath.Clean(strings.Trim(strings.TrimSpace(p), `"`))
	for i := 0; i < 4 && p != "" && p != "." && p != string(filepath.Separator); i++ {
		if isGameDir(p) {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}
	return ""
}
