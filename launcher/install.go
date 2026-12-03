package main

// Installing UE4SS and the SB COOP mod, with a backup of the mod before every
// change and a way back.
//
// Mod package: a zip with a folder that contains Scripts/main.lua (for example
// SBCOOP/...). Its content replaces the mod folder, except the files
// made while playing (logs, files shared with the relay), which are kept.

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxZipFiles    = 5000
	maxZipTotal    = 500 << 20
	keepBackups    = 10
	backupPrefix   = "mod-"
	ue4ssKnown400  = "3843d81a8280096b0de3c750eebf15507e374c250dc551cbf07e7be7acc1e2ba" // ue4ss\UE4SS.dll of UE4SS_v4.0.0.zip
	requiredUE4SS  = "4.0.0"
	backupTimeForm = "20060102-150405"
)

var modVersionRe = regexp.MustCompile(`(?m)^\s*local\s+MOD_VERSION\s*=\s*"([^"]+)"`)

// Version written in main.lua (local MOD_VERSION = "x.y.z").
func modVersionFromLua(data []byte) string {
	if m := modVersionRe.FindSubmatch(data); m != nil {
		return string(m[1])
	}
	return ""
}

func modVersionIn(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "Scripts", "main.lua"))
	if err != nil {
		return ""
	}
	if v := modVersionFromLua(data); v != "" {
		return v
	}
	return "unknown"
}

// Files written while playing, kept when the mod is installed or restored.
func isRuntimeFile(rel string) bool {
	if strings.ContainsAny(rel, `/\`) {
		return false
	}
	n := strings.ToLower(rel)
	for _, p := range []string{"research_log_", "relais_log_", "bridge_", "net_in_", "instance_", "anims_"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return n == "relais_config.txt" || n == "relais_a.txt" || n == "relais_b.txt"
}

// ---------------------------------------------------------------------------
// Zip helpers
// ---------------------------------------------------------------------------

// Safe relative path of a zip entry, with "/" separators ("" = refuse).
func safeZipPath(name string) string {
	n := strings.ReplaceAll(name, `\`, "/")
	if n == "" || strings.HasPrefix(n, "/") || strings.Contains(n, ":") {
		return ""
	}
	clean := path.Clean(n)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	return clean
}

func checkZip(zr *zip.Reader) error {
	if len(zr.File) > maxZipFiles {
		return errors.New("the zip has too many files")
	}
	var total uint64
	for _, f := range zr.File {
		if safeZipPath(f.Name) == "" {
			return fmt.Errorf("the zip contains a forbidden path: %s", f.Name)
		}
		total += f.UncompressedSize64
	}
	if total > maxZipTotal {
		return errors.New("the zip is too big once extracted")
	}
	return nil
}

func extractFile(f *zip.File, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// Folder of the mod inside the zip: the one that holds Scripts/main.lua
// ("" when main.lua is at the root). ok is false when there is none.
func modRootInZip(zr *zip.Reader) (root string, version string, ok bool) {
	best := -1
	for _, f := range zr.File {
		p := safeZipPath(f.Name)
		if p == "Scripts/main.lua" || strings.HasSuffix(p, "/Scripts/main.lua") {
			r := strings.TrimSuffix(p, "Scripts/main.lua")
			if best < 0 || len(r) < best {
				best, root = len(r), r
				if rc, err := f.Open(); err == nil {
					data, _ := io.ReadAll(io.LimitReader(rc, 4<<20))
					rc.Close()
					version = modVersionFromLua(data)
				}
			}
		}
	}
	return root, version, best >= 0
}

// ---------------------------------------------------------------------------
// Mod backups
// ---------------------------------------------------------------------------

type backupInfo struct {
	File    string `json:"file"` // file name in the backups folder
	Version string `json:"version"`
	Date    string `json:"date"`
	Size    int64  `json:"size"`
}

var backupNameRe = regexp.MustCompile(`^mod-(.+)-(\d{8}-\d{6})\.zip$`)

// Saves the mod folder (without the files made while playing) to a zip.
func backupMod(modDir, backupsDir string, now time.Time) (string, error) {
	if !isModDir(modDir) {
		return "", nil // nothing to back up
	}
	ver := modVersionIn(modDir)
	if !regexp.MustCompile(`^[0-9A-Za-z.\-]{1,32}$`).MatchString(ver) {
		ver = "unknown"
	}
	if err := os.MkdirAll(backupsDir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s%s-%s.zip", backupPrefix, ver, now.Format(backupTimeForm))
	dest := filepath.Join(backupsDir, name)
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(f)
	werr := filepath.Walk(modDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(modDir, p)
		if info.IsDir() || isRuntimeFile(rel) {
			return nil
		}
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		in.Close()
		return err
	})
	if err := zw.Close(); werr == nil {
		werr = err
	}
	if err := f.Close(); werr == nil {
		werr = err
	}
	if werr != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("backup failed: %v", werr)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", err
	}
	pruneBackups(backupsDir)
	return name, nil
}

func listBackups(backupsDir string) []backupInfo {
	entries, _ := os.ReadDir(backupsDir)
	var out []backupInfo
	for _, e := range entries {
		m := backupNameRe.FindStringSubmatch(e.Name())
		if m == nil || e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		date := m[2]
		if t, err := time.ParseInLocation(backupTimeForm, m[2], time.Local); err == nil {
			date = t.Format("2 Jan 2006, 15:04")
		}
		out = append(out, backupInfo{File: e.Name(), Version: m[1], Date: date, Size: info.Size()})
	}
	sort.Slice(out, func(i, j int) bool {
		return backupNameRe.FindStringSubmatch(out[i].File)[2] > backupNameRe.FindStringSubmatch(out[j].File)[2]
	})
	return out
}

func pruneBackups(backupsDir string) {
	list := listBackups(backupsDir)
	for i := keepBackups; i < len(list); i++ {
		os.Remove(filepath.Join(backupsDir, list[i].File))
	}
}

// ---------------------------------------------------------------------------
// Mod install, restore
// ---------------------------------------------------------------------------

var installMu sync.Mutex // one install at a time

// Removes the mod files, keeping the files made while playing.
func clearModDir(modDir string) error {
	var files, dirs []string
	err := filepath.Walk(modDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(modDir, p)
		if rel == "." {
			return nil
		}
		if info.IsDir() {
			dirs = append(dirs, p)
		} else if !isRuntimeFile(rel) {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		os.Remove(d) // only empty folders go
	}
	return nil
}

// Copies the mod found in a zip into modDir (which is emptied first).
func extractMod(zr *zip.Reader, root, modDir string) error {
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		return err
	}
	if err := clearModDir(modDir); err != nil {
		return err
	}
	for _, f := range zr.File {
		p := safeZipPath(f.Name)
		if !strings.HasPrefix(p, root) || strings.HasSuffix(f.Name, "/") {
			continue
		}
		rel := strings.TrimPrefix(p, root)
		if rel == "" || isRuntimeFile(rel) {
			continue
		}
		if err := extractFile(f, filepath.Join(modDir, filepath.FromSlash(rel))); err != nil {
			return err
		}
	}
	if !isModDir(modDir) {
		return errors.New("Scripts\\main.lua is missing after the install")
	}
	return nil
}

type installResult struct {
	Version string `json:"version"`
	Backup  string `json:"backup"`
	Message string `json:"message"`
}

// Installs or updates the mod from a zip. The current mod is backed up first;
// if anything fails, it is put back.
func installModZip(zipPath, modDir, backupsDir string, now time.Time) (installResult, error) {
	installMu.Lock()
	defer installMu.Unlock()
	var res installResult
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return res, fmt.Errorf("this file is not a valid zip: %v", err)
	}
	defer zr.Close()
	if err := checkZip(&zr.Reader); err != nil {
		return res, err
	}
	root, ver, ok := modRootInZip(&zr.Reader)
	if !ok {
		return res, errors.New("this zip does not contain the SB COOP mod (no Scripts/main.lua)")
	}
	res.Version = ver
	if res.Version == "" {
		res.Version = "unknown"
	}
	res.Backup, err = backupMod(modDir, backupsDir, now)
	if err != nil {
		return res, err
	}
	if err := extractMod(&zr.Reader, root, modDir); err != nil {
		if res.Backup != "" {
			if rerr := restoreFrom(filepath.Join(backupsDir, res.Backup), modDir); rerr != nil {
				return res, fmt.Errorf("install failed (%v) and the previous version could not be put back (%v); it is in %s", err, rerr, res.Backup)
			}
			return res, fmt.Errorf("install failed, the previous version was put back: %v", err)
		}
		return res, fmt.Errorf("install failed: %v", err)
	}
	res.Message = "SB COOP " + res.Version + " installed."
	if res.Backup != "" {
		res.Message += " The previous version was backed up."
	}
	if old, err := removeLegacyMod(modDir, backupsDir, now.Add(time.Second)); err != nil {
		res.Message += " The old SBCoopResearch folder could not be removed (" + err.Error() + "): delete it by hand, or the game loads the mod twice."
	} else if old != "" {
		res.Message += " The old SBCoopResearch folder was backed up and removed."
	}
	return res, nil
}

// Removes the mod folder of the test versions (Mods\SBCoopResearch) after a
// backup, and its line in ue4ss\Mods\mods.txt. Returns the backup name, or ""
// when there was no old folder.
func removeLegacyMod(modDir, backupsDir string, now time.Time) (string, error) {
	mods := filepath.Dir(modDir)
	legacy := filepath.Join(mods, legacyModFolderName)
	if strings.EqualFold(filepath.Base(modDir), legacyModFolderName) {
		return "", nil
	}
	cleanModsTxt(filepath.Join(mods, "mods.txt"), legacyModFolderName)
	if _, err := os.Stat(legacy); err != nil {
		return "", nil
	}
	backup, err := backupMod(legacy, backupsDir, now)
	if err != nil {
		return "", err
	}
	if err := os.RemoveAll(legacy); err != nil {
		return backup, err
	}
	if backup == "" {
		backup = legacyModFolderName
	}
	return backup, nil
}

// Drops the lines "<name> : 0/1" of a UE4SS mods.txt, keeping everything else.
func cleanModsTxt(path, name string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.SplitAfter(string(data), "\n")
	out := make([]string, 0, len(lines))
	changed := false
	for _, l := range lines {
		mod := strings.TrimSpace(strings.SplitN(l, ":", 2)[0])
		if strings.EqualFold(mod, name) {
			changed = true
			continue
		}
		out = append(out, l)
	}
	if changed {
		os.WriteFile(path, []byte(strings.Join(out, "")), 0o644)
	}
}

func restoreFrom(backupPath, modDir string) error {
	zr, err := zip.OpenReader(backupPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	if err := checkZip(&zr.Reader); err != nil {
		return err
	}
	root, _, ok := modRootInZip(&zr.Reader)
	if !ok {
		return errors.New("this backup does not contain the mod")
	}
	return extractMod(&zr.Reader, root, modDir)
}

// Goes back to a backup. The mod installed now is backed up first.
func restoreModBackup(file, modDir, backupsDir string, now time.Time) (installResult, error) {
	if backupNameRe.FindStringSubmatch(file) == nil || filepath.Base(file) != file {
		return installResult{}, errors.New("unknown backup")
	}
	p := filepath.Join(backupsDir, file)
	if !fileExists(p) {
		return installResult{}, errors.New("this backup no longer exists")
	}
	res, err := installModZip(p, modDir, backupsDir, now)
	if err == nil {
		res.Message = "SB COOP " + res.Version + " restored. The version you had was backed up."
	}
	return res, err
}

// ---------------------------------------------------------------------------
// UE4SS
// ---------------------------------------------------------------------------

type ue4ssInfo struct {
	State   string `json:"state"` // ok, other, old, missing
	Version string `json:"version"`
}

type hashCacheEntry struct {
	size int64
	mod  time.Time
	sum  string
}

var (
	hashCacheMu sync.Mutex
	hashCache   = map[string]hashCacheEntry{}
)

// SHA-256 of a file, remembered while the file does not change.
func cachedSHA256(p string) string {
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	hashCacheMu.Lock()
	e, ok := hashCache[p]
	hashCacheMu.Unlock()
	if ok && e.size == st.Size() && e.mod.Equal(st.ModTime()) {
		return e.sum
	}
	sum, _, err := fileSHA256(p)
	if err != nil {
		return ""
	}
	hashCacheMu.Lock()
	hashCache[p] = hashCacheEntry{size: st.Size(), mod: st.ModTime(), sum: sum}
	hashCacheMu.Unlock()
	return sum
}

func ue4ssStatus(win64 string) ue4ssInfo {
	dll := filepath.Join(win64, "ue4ss", "UE4SS.dll")
	switch {
	case fileExists(filepath.Join(win64, "dwmapi.dll")) && fileExists(dll):
		if cachedSHA256(dll) == ue4ssKnown400 {
			return ue4ssInfo{State: "ok", Version: requiredUE4SS}
		}
		return ue4ssInfo{State: "other", Version: "another version"}
	case fileExists(filepath.Join(win64, "UE4SS.dll")):
		return ue4ssInfo{State: "old", Version: "3.x (old layout)"}
	}
	return ueMissing
}

var ueMissing = ue4ssInfo{State: "missing"}

// Installs UE4SS from its zip into Win64. Settings and the list of enabled
// mods already there are kept; other mods are not touched.
func installUE4SSZip(zipPath, win64 string) error {
	installMu.Lock()
	defer installMu.Unlock()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("this file is not a valid zip: %v", err)
	}
	defer zr.Close()
	if err := checkZip(&zr.Reader); err != nil {
		return err
	}
	has := map[string]bool{}
	for _, f := range zr.File {
		has[safeZipPath(f.Name)] = true
	}
	if !has["dwmapi.dll"] || !has["ue4ss/UE4SS.dll"] {
		return errors.New("this zip is not UE4SS 4 (dwmapi.dll and ue4ss/UE4SS.dll expected at its root)")
	}
	if !dirExists(win64) {
		return errors.New("the game folder is not found")
	}
	keep := map[string]bool{"ue4ss/UE4SS-settings.ini": true, "ue4ss/Mods/mods.txt": true}
	for _, f := range zr.File {
		p := safeZipPath(f.Name)
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		dest := filepath.Join(win64, filepath.FromSlash(p))
		if keep[p] && fileExists(dest) {
			continue
		}
		if err := extractFile(f, dest); err != nil {
			return fmt.Errorf("UE4SS install failed: %v", err)
		}
	}
	return nil
}
