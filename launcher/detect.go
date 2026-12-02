package main

// Finds Security Breach installs.
//   - Steam: each library listed in <Steam>\steamapps\libraryfolders.vdf, game
//     folder steamapps\common\Quarters (folder name checked on the developer's PC).
//   - Epic Games: the *.item files (JSON) of
//     C:\ProgramData\Epic\EpicGamesLauncher\Data\Manifests, fields InstallLocation,
//     AppName, CatalogNamespace and CatalogItemId.
// Every candidate is checked on disk (isGameDir): nothing is assumed from names.

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const steamGameFolder = "Quarters"

type gameInstall struct {
	Store   string `json:"store"` // "Steam", "Epic Games" or "Folder"
	Path    string `json:"path"`
	EpicURI string `json:"-"` // Epic launch address, if known
}

type detectEnv struct {
	steamRoots    []string // Steam folders (registry, usual places)
	epicManifests string   // folder with the Epic *.item files
}

var (
	vdfPathRe = regexp.MustCompile(`"path"\s+"((?:[^"\\]|\\.)*)"`)
	vdfOldRe  = regexp.MustCompile(`(?m)^\s*"\d+"\s+"((?:[^"\\]|\\.)*)"`)
)

func unescapeVDF(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Library folders listed in a libraryfolders.vdf (recent and old formats).
func parseLibraryFolders(data string) []string {
	var out []string
	for _, m := range vdfPathRe.FindAllStringSubmatch(data, -1) {
		out = append(out, unescapeVDF(m[1]))
	}
	for _, m := range vdfOldRe.FindAllStringSubmatch(data, -1) {
		if v := unescapeVDF(m[1]); strings.ContainsAny(v, `:/\`) {
			out = append(out, v)
		}
	}
	return out
}

func steamLibraries(root string) []string {
	libs := []string{root}
	for _, f := range []string{
		filepath.Join(root, "steamapps", "libraryfolders.vdf"),
		filepath.Join(root, "config", "libraryfolders.vdf"),
	} {
		if data, err := os.ReadFile(f); err == nil {
			libs = append(libs, parseLibraryFolders(string(data))...)
		}
	}
	return libs
}

type epicItem struct {
	InstallLocation   string `json:"InstallLocation"`
	AppName           string `json:"AppName"`
	CatalogNamespace  string `json:"CatalogNamespace"`
	CatalogItemID     string `json:"CatalogItemId"`
	MainGameAppName   string `json:"MainGameAppName"`
	DisplayName       string `json:"DisplayName"`
	IncompleteInstall bool   `json:"bIsIncompleteInstall"`
}

// Launch address of an Epic game: apps/<namespace>:<item>:<app> when known,
// apps/<app> otherwise.
func epicLaunchURI(it epicItem) string {
	app := it.AppName
	if app == "" {
		return ""
	}
	path := url.PathEscape(app)
	if it.CatalogNamespace != "" && it.CatalogItemID != "" {
		path = url.PathEscape(it.CatalogNamespace) + "%3A" + url.PathEscape(it.CatalogItemID) + "%3A" + url.PathEscape(app)
	}
	return "com.epicgames.launcher://apps/" + path + "?action=launch&silent=true"
}

func epicInstalls(dir string) []gameInstall {
	var out []gameInstall
	files, _ := filepath.Glob(filepath.Join(dir, "*.item"))
	sort.Strings(files)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil || len(data) > 1<<20 {
			continue
		}
		var it epicItem
		if json.Unmarshal(data, &it) != nil || it.IncompleteInstall {
			continue
		}
		if p := filepath.Clean(it.InstallLocation); isGameDir(p) {
			out = append(out, gameInstall{Store: "Epic Games", Path: p, EpicURI: epicLaunchURI(it)})
		}
	}
	return out
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// All installs found, Steam first, without duplicates.
func detectGames(env detectEnv) []gameInstall {
	var out []gameInstall
	add := func(g gameInstall) {
		for _, o := range out {
			if samePath(o.Path, g.Path) {
				return
			}
		}
		out = append(out, g)
	}
	for _, root := range env.steamRoots {
		if root == "" || !dirExists(root) {
			continue
		}
		for _, lib := range steamLibraries(root) {
			if p := filepath.Join(lib, "steamapps", "common", steamGameFolder); isGameDir(p) {
				add(gameInstall{Store: "Steam", Path: filepath.Clean(p)})
			}
		}
	}
	if env.epicManifests != "" {
		for _, g := range epicInstalls(env.epicManifests) {
			add(g)
		}
	}
	return out
}

// Store of a folder chosen by hand.
func describeGameDir(p string, found []gameInstall) gameInstall {
	for _, g := range found {
		if samePath(g.Path, p) {
			return g
		}
	}
	if strings.Contains(strings.ToLower(filepath.ToSlash(p)), "/steamapps/common/") {
		return gameInstall{Store: "Steam", Path: p}
	}
	return gameInstall{Store: "Folder", Path: p}
}

// The game to use: the folder saved in the settings if it is still valid,
// otherwise the first install found.
func pickGame(saved string, found []gameInstall) gameInstall {
	if saved != "" && isGameDir(saved) {
		return describeGameDir(saved, found)
	}
	if len(found) > 0 {
		return found[0]
	}
	return gameInstall{}
}

func currentGame(s appSettings) gameInstall {
	return pickGame(s.GameDir, detectGames(systemDetectEnv()))
}
