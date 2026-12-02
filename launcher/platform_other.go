//go:build !windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Outside Windows the launcher only runs for tests and development: actions
// on the desktop are written to the standard output instead.
func platformOpenURL(u string) error        { fmt.Println("open link:", u); return nil }
func platformOpenPath(p string) error       { fmt.Println("open folder:", p); return nil }
func platformGameRunning() bool             { return false }
func platformStartGame(g gameInstall) error { fmt.Println("start game:", g.Store, g.Path); return nil }
func platformWebView2Version() string       { return "not on Windows" }

func platformDocuments() string {
	if d := os.Getenv("SBCOOP_DOCUMENTS"); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Documents")
}

func platformDownloads() string {
	if d := os.Getenv("SBCOOP_DOWNLOADS"); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Downloads")
}
