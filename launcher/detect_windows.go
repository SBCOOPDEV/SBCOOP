//go:build windows

package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

func regString(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return filepath.Clean(v)
}

// Steam folders from the registry, then the usual places on every drive.
func systemDetectEnv() detectEnv {
	var roots []string
	roots = append(roots,
		regString(registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"),
		regString(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"),
		regString(registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"),
	)
	for d := 'C'; d <= 'Z'; d++ {
		drive := string(d) + `:\`
		if !dirExists(drive) {
			continue
		}
		for _, sub := range []string{`Program Files (x86)\Steam`, `Program Files\Steam`, `Steam`, `SteamLibrary`, `Games\Steam`} {
			roots = append(roots, filepath.Join(drive, sub))
		}
	}
	pd := os.Getenv("ProgramData")
	if pd == "" {
		pd = `C:\ProgramData`
	}
	return detectEnv{steamRoots: roots, epicManifests: filepath.Join(pd, "Epic", "EpicGamesLauncher", "Data", "Manifests")}
}
