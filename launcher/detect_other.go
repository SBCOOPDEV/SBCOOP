//go:build !windows

package main

import "os"

// Outside Windows (tests, development): folders given by environment variables.
func systemDetectEnv() detectEnv {
	return detectEnv{steamRoots: []string{os.Getenv("SBCOOP_STEAM")}, epicManifests: os.Getenv("SBCOOP_EPIC")}
}
