// sbcoop-release: tool for the SB COOP developer, run on his own PC.
//
//	sbcoop-release keygen
//	    makes the update key pair. The private key stays on your PC (never in
//	    the repository); the public key goes into the launcher (update_key.pub).
//	sbcoop-release manifest -tag v0.0.1 -mod sb-coop-mod-0.0.1.zip [-launcher sbcoop-launcher.exe -launcher-version 0.0.1]
//	                        [-ue4ss UE4SS_v4.0.0.zip -ue4ss-version 4.0.0] [-channel stable|beta] [-min-launcher 0.0.1] [-notes notes.md]
//	    writes manifest.json (sizes and SHA-256 computed from the files; the
//	    other channel of an existing manifest.json is kept).
//	sbcoop-release sign -key sbcoop-update-private-key.txt manifest.json
//	    writes manifest.json.sig.
//	sbcoop-release verify -pub sbcoop-update-public-key.txt manifest.json
//	    checks the signature like the launcher does.
package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"sbcoop/launcher/internal/update"
)

const (
	privFile   = "sbcoop-update-private-key.txt"
	pubFile    = "sbcoop-update-public-key.txt"
	urlPattern = "https://github.com/SBCOOPDEV/SBCOOP/releases/download/%s/%s"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = keygen(os.Args[2:])
	case "manifest":
		err = manifest(os.Args[2:])
	case "sign":
		err = sign(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Println("ERROR:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Println("sbcoop-release keygen | manifest | sign | verify  (see the guide: LISEZMOI)")
	os.Exit(2)
}

func keygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	dir := fs.String("dir", ".", "folder for the two key files")
	fs.Parse(args)
	priv, pub := filepath.Join(*dir, privFile), filepath.Join(*dir, pubFile)
	if _, err := os.Stat(priv); err == nil {
		return fmt.Errorf("%s already exists: keep it, a new key would stop every installed launcher from updating", priv)
	}
	p, s, err := update.GenerateKey()
	if err != nil {
		return err
	}
	if err := os.WriteFile(priv, []byte(s+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(pub, []byte(p+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Println("Private key (secret, keep it safe, never share it or put it on GitHub):", priv)
	fmt.Println("Public key (goes into the launcher):", pub)
	fmt.Println(p)
	return nil
}

var modVersionRe = regexp.MustCompile(`(?m)^\s*local\s+MOD_VERSION\s*=\s*"([^"]+)"`)

// Version of the mod written in Scripts/main.lua inside its zip.
func modVersionOfZip(p string) (string, error) {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, f := range zr.File {
		n := path.Clean(strings.ReplaceAll(f.Name, `\`, "/"))
		if n == "Scripts/main.lua" || strings.HasSuffix(n, "/Scripts/main.lua") {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			data, _ := io.ReadAll(io.LimitReader(rc, 4<<20))
			rc.Close()
			if m := modVersionRe.FindSubmatch(data); m != nil {
				return string(m[1]), nil
			}
		}
	}
	return "", errors.New("no MOD_VERSION in Scripts/main.lua of " + p)
}

func component(file, version, tag string) (*update.Component, error) {
	if file == "" {
		return nil, nil
	}
	if !update.ValidVersion(version) {
		return nil, fmt.Errorf("invalid version %q for %s", version, file)
	}
	sum, size, err := update.FileSHA256(file)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(file)
	if strings.ContainsAny(name, " %#?") {
		return nil, fmt.Errorf("rename %q without spaces or special characters: it becomes a web address", name)
	}
	return &update.Component{Version: version, URL: fmt.Sprintf(urlPattern, tag, name), SHA256: sum, Size: size}, nil
}

func manifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ExitOnError)
	tag := fs.String("tag", "", "tag of the GitHub release that will hold the files, e.g. v0.0.1")
	channel := fs.String("channel", "stable", "stable or beta")
	launcher := fs.String("launcher", "", "sbcoop-launcher.exe")
	launcherVer := fs.String("launcher-version", "", "version of this launcher")
	mod := fs.String("mod", "", "zip of the mod (version read from Scripts/main.lua)")
	ue4ss := fs.String("ue4ss", "", "UE4SS zip")
	ue4ssVer := fs.String("ue4ss-version", "4.0.0", "UE4SS version")
	minLauncher := fs.String("min-launcher", "", "oldest launcher allowed to install this mod")
	notes := fs.String("notes", "", "patch notes file (markdown), shown when GitHub cannot be reached")
	out := fs.String("out", "manifest.json", "file to write (its other channel is kept)")
	fs.Parse(args)
	if *tag == "" || (*channel != "stable" && *channel != "beta") {
		return errors.New("give -tag (e.g. v0.0.1) and -channel stable or beta")
	}
	m := &update.Manifest{Format: update.FormatVersion, Project: update.ProjectName, Channels: map[string]*update.Channel{}}
	if data, err := os.ReadFile(*out); err == nil {
		if err := json.Unmarshal(data, m); err != nil {
			return fmt.Errorf("%s cannot be read: %v", *out, err)
		}
	}
	ch := &update.Channel{MinLauncher: *minLauncher, Published: time.Now().UTC().Format(time.RFC3339)}
	var err error
	if ch.Launcher, err = component(*launcher, *launcherVer, *tag); err != nil {
		return err
	}
	if *mod != "" {
		v, err := modVersionOfZip(*mod)
		if err != nil {
			return err
		}
		if ch.Mod, err = component(*mod, v, *tag); err != nil {
			return err
		}
	}
	if *ue4ss != "" {
		if ch.UE4SS, err = component(*ue4ss, *ue4ssVer, *tag); err != nil {
			return err
		}
	}
	if *notes != "" {
		data, err := os.ReadFile(*notes)
		if err != nil {
			return err
		}
		ch.Notes = string(data)
	}
	if old := m.Channels[*channel]; old != nil { // keep the files not given this time
		if ch.Launcher == nil {
			ch.Launcher = old.Launcher
		}
		if ch.Mod == nil {
			ch.Mod = old.Mod
		}
		if ch.UE4SS == nil {
			ch.UE4SS = old.UE4SS
		}
	}
	m.Channels[*channel] = ch
	if m.Channels["stable"] == nil {
		return errors.New("make the stable channel first")
	}
	if err := m.Validate(); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Println("Written:", *out, "- now sign it: sbcoop-release sign -key", privFile, *out)
	return nil
}

func sign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	keyFile := fs.String("key", privFile, "private key file")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("give the manifest.json file to sign")
	}
	keyText, err := os.ReadFile(*keyFile)
	if err != nil {
		return err
	}
	priv, err := update.ParsePrivateKey(string(keyText))
	if err != nil {
		return err
	}
	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	sig := update.Sign(data, priv)
	pub, _ := update.ParsePublicKey(update.PublicKeyOf(priv))
	if _, err := update.Verify(data, []byte(sig), pub); err != nil {
		return fmt.Errorf("the manifest is not valid: %v", err)
	}
	if err := os.WriteFile(fs.Arg(0)+".sig", []byte(sig), 0o644); err != nil {
		return err
	}
	fmt.Println("Written:", fs.Arg(0)+".sig")
	fmt.Println("Put manifest.json and manifest.json.sig in the GitHub release, with the files they list.")
	return nil
}

func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	pubFileName := fs.String("pub", pubFile, "public key file")
	fs.Parse(args)
	if fs.NArg() < 1 {
		return errors.New("give the manifest.json file")
	}
	pubText, err := os.ReadFile(*pubFileName)
	if err != nil {
		return err
	}
	pub, err := update.ParsePublicKey(string(pubText))
	if err != nil {
		return err
	}
	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	sigPath := fs.Arg(0) + ".sig"
	if fs.NArg() > 1 {
		sigPath = fs.Arg(1)
	}
	sig, err := os.ReadFile(sigPath)
	if err != nil {
		return err
	}
	m, err := update.Verify(data, sig, pub)
	if err != nil {
		return err
	}
	for name, c := range m.Channels {
		fmt.Printf("%s:", name)
		if c.Launcher != nil {
			fmt.Printf(" launcher %s", c.Launcher.Version)
		}
		if c.Mod != nil {
			fmt.Printf(" mod %s", c.Mod.Version)
		}
		if c.UE4SS != nil {
			fmt.Printf(" UE4SS %s", c.UE4SS.Version)
		}
		fmt.Println()
	}
	fmt.Println("Signature OK.")
	return nil
}
