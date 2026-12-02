//go:build windows

package main

import (
	"os"
	"syscall"
)

// The launcher is a window program (-H windowsgui): it has no console. For the
// console mode, open one: a new console window for the questions, or the
// console of the command prompt it was started from when options are given.
func setupConsole(interactive bool) {
	k := syscall.NewLazyDLL("kernel32.dll")
	const attachParentProcess = uintptr(0xFFFFFFFF) // ATTACH_PARENT_PROCESS = (DWORD)-1
	attached := false
	if !interactive {
		r, _, _ := k.NewProc("AttachConsole").Call(attachParentProcess)
		attached = r != 0
	}
	if !attached {
		k.NewProc("AllocConsole").Call()
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
	k.NewProc("SetConsoleOutputCP").Call(65001)
	k.NewProc("SetConsoleCP").Call(65001)
}
