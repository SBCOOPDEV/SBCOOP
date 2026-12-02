package main

// Console mode (backup when the launcher window cannot be used). Same questions
// and options as the old standalone relay 0.1.0 to 0.3.0; the French option
// names still work.

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
)

type cliOptions struct {
	host, console, updated bool
	join, password, inst   string
	dir, name, dev         string
	port, ghosts           int
}

// Parses the command line. French names (old relay 0.1.0 to 0.3.0) and English
// names are both accepted.
func parseFlags(args []string) (cliOptions, *flag.FlagSet, error) {
	var o cliOptions
	fs := flag.NewFlagSet("sbcoop-launcher", flag.ContinueOnError)
	fs.BoolVar(&o.host, "host", false, "host a session (console)")
	fs.BoolVar(&o.host, "heberger", false, "same as -host")
	fs.StringVar(&o.join, "join", "", "address of the host to join (console)")
	fs.StringVar(&o.join, "rejoindre", "", "same as -join")
	fs.IntVar(&o.port, "port", 0, "UDP port (default 7777)")
	fs.StringVar(&o.password, "password", "", "session password")
	fs.StringVar(&o.password, "mdp", "", "same as -password")
	fs.StringVar(&o.inst, "copy", "", "game copy to link: A or B (default A)")
	fs.StringVar(&o.inst, "exemplaire", "", "same as -copy")
	fs.StringVar(&o.dir, "dir", "", "SBCOOP mod folder (default: found automatically)")
	fs.StringVar(&o.dir, "dossier", "", "same as -dir")
	fs.StringVar(&o.name, "name", "", "name shown to the other players")
	fs.StringVar(&o.name, "nom", "", "same as -name")
	fs.IntVar(&o.ghosts, "ghosts", 0, "solo test without network: 1 to 3 ghost players")
	fs.IntVar(&o.ghosts, "fantomes", 0, "same as -ghosts")
	fs.BoolVar(&o.console, "console", false, "use the console instead of the window")
	fs.BoolVar(&o.updated, "updated", false, "internal: started by a launcher update")
	fs.StringVar(&o.dev, "devserver", "", "internal (tests): serve the interface on this address, e.g. 127.0.0.1:8765")
	err := fs.Parse(args)
	return o, fs, err
}

func ask(sc *bufio.Scanner, prompt, def string) string {
	if def != "" {
		fmt.Printf("%s [%s]: ", prompt, def)
	} else {
		fmt.Printf("%s: ", prompt)
	}
	if !sc.Scan() {
		return def
	}
	v := strings.TrimSpace(sc.Text())
	if v == "" {
		return def
	}
	return v
}

func fatal(msg string, interactive bool) {
	fmt.Println("ERROR: " + msg)
	if interactive {
		fmt.Println("Press Enter to close.")
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
	os.Exit(1)
}

// Mod folder for the console: the given one, the launcher folder if the mod
// is there (like the old relay), or the mod of the game found by the launcher.
func consoleModDir(given string) string {
	if given != "" {
		return given
	}
	if isModDir(exeDir()) {
		return exeDir()
	}
	if g := currentGame(loadAppSettings(appDataDir())); g.Path != "" && isModDir(modDirOf(g.Path)) {
		return modDirOf(g.Path)
	}
	return exeDir()
}

func runConsole(o cliOptions) {
	setupConsole(!o.host && o.join == "" && o.ghosts == 0)
	interactive := !o.host && o.join == "" && o.ghosts == 0
	sc := bufio.NewScanner(os.Stdin)
	fmt.Printf("SB COOP launcher %s - console mode (network relay)\n\n", launcherVersion)

	if o.ghosts != 0 && (o.host || o.join != "") {
		fatal("-ghosts cannot be used with -host or -join", false)
	}
	c := config{host: o.host, hostAddr: o.join, port: o.port, password: o.password,
		inst: o.inst, dir: consoleModDir(o.dir), name: o.name, ghosts: o.ghosts}
	if interactive {
		fmt.Println("1. Host a session")
		fmt.Println("2. Join a session")
		fmt.Println("3. Solo test (ghost players, no network)")
		switch ask(sc, "Choice", "1") {
		case "1":
			c.host = true
		case "2":
			c.hostAddr = ask(sc, "Host address", "127.0.0.1")
		case "3":
			c.ghosts = maxGhosts
			if v, err := strconv.Atoi(ask(sc, "Number of ghost players (1 to 3)", "3")); err == nil {
				c.ghosts = v
			}
		default:
			fatal("unknown choice", true)
		}
	}
	if interactive && c.ghosts == 0 {
		if c.port == 0 {
			c.port = 7777
			if v, err := strconv.Atoi(ask(sc, "UDP port", "7777")); err == nil {
				c.port = v
			}
		}
		if c.password == "" {
			c.password = ask(sc, "Session password (the same for everyone)", "")
		}
	}
	if interactive && c.inst == "" {
		c.inst = ask(sc, "Game copy to link (A, or B for a second game on this PC)", "A")
	}
	r, err := startRelay(c, nil)
	if err != nil {
		fatal(err.Error(), interactive)
	}
	r.logf("Keep this window open while you play. Press Ctrl+C to stop.")

	// Ctrl+C, and on Windows the close button of the console (received as
	// SIGTERM): clean stop, BYE sent to the other players.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	stop := make(chan struct{})
	go func() {
		<-sig
		close(stop)
	}()
	r.run(stop)
}
