// SB COOP launcher: installs and updates the SB COOP mod, starts the game and
// runs the network relay (host, join, solo test). Windows window with
// WebView2; console mode as a backup.
package main

import (
	"fmt"
	"os"
	"runtime"
)

func main() {
	o, fs, err := parseFlags(os.Args[1:])
	if err != nil {
		os.Exit(2)
	}
	switch {
	case o.dev != "":
		if err := runDevServer(o.dev); err != nil {
			fmt.Println("ERROR:", err)
			os.Exit(1)
		}
	case o.console || o.host || o.join != "" || o.ghosts != 0 || fs.NFlag() > boolFlag(o.updated):
		runConsole(o)
	case runtime.GOOS == "windows":
		runLauncher(o)
	default:
		runConsole(o)
	}
}

func boolFlag(b bool) int {
	if b {
		return 1
	}
	return 0
}
