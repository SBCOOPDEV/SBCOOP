package main

// Launcher self-update: the new exe is downloaded next to the current one and
// checked; the running exe is renamed (Windows allows renaming a running
// program, not deleting it), the new one takes its name, it is started and the
// old one is deleted at the next start.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func oldExePath(exe string) string { return exe + ".old" }
func newExePath(exe string) string { return exe + ".new" }

// Deletes what an earlier update left behind (tries for a few seconds, the
// old process may still be closing).
func cleanupAfterUpdate(exe string, wait time.Duration) {
	os.Remove(newExePath(exe) + ".part")
	deadline := time.Now().Add(wait)
	for {
		err := os.Remove(oldExePath(exe))
		if err == nil || errors.Is(err, os.ErrNotExist) || time.Now().After(deadline) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Puts the checked new exe in place of the running one.
func swapLauncherExe(exe, newFile string) error {
	if !fileExists(newFile) {
		return errors.New("the new launcher file is missing")
	}
	old := oldExePath(exe)
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return fmt.Errorf("could not rename the running launcher: %v", err)
	}
	if err := os.Rename(newFile, exe); err != nil {
		if rerr := os.Rename(old, exe); rerr != nil {
			return fmt.Errorf("update failed (%v) and the launcher could not be put back (%v): rename %s to %s",
				err, rerr, filepath.Base(old), filepath.Base(exe))
		}
		return fmt.Errorf("update failed, nothing was changed: %v", err)
	}
	return nil
}

// Starts a program without waiting (replaced in tests).
var startDetached = func(path string, args ...string) error {
	cmd := exec.Command(path, args...)
	cmd.Dir = filepath.Dir(path)
	return cmd.Start()
}
