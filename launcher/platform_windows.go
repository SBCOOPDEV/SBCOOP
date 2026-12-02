//go:build windows

package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

func shellOpen(target string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

func platformOpenURL(u string) error {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "com.epicgames.launcher://") {
		return errors.New("address not allowed")
	}
	return shellOpen(u)
}

func platformOpenPath(p string) error { return shellOpen(p) }

// True when Security Breach is running (any copy).
func platformGameRunning() bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		name := strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))
		if name == strings.ToLower(shippingExeName) || name == gameExeName {
			return true
		}
	}
	return false
}

// Epic: through the Epic Games launcher (its rights check). Steam and folders:
// the game's own fnaf9.exe, like a double click.
func platformStartGame(g gameInstall) error {
	if g.Store == "Epic Games" && g.EpicURI != "" {
		return platformOpenURL(g.EpicURI)
	}
	exe := filepath.Join(g.Path, gameExeName)
	if !fileExists(exe) {
		exe = filepath.Join(win64Of(g.Path), shippingExeName)
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	return cmd.Start()
}

func platformDocuments() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil {
		return p
	}
	return filepath.Join(localAppData(), "..", "..", "Documents")
}

func platformDownloads() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil {
		return p
	}
	return platformDocuments()
}

func platformWebView2Version() string {
	v, err := webviewloader.GetInstalledVersion()
	if err != nil || v == "" {
		return "not found"
	}
	return v
}
