package main

// Tools screen: save backups, log export, port test, connection test.

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"sbcoop/launcher/internal/update"
)

func fileSHA256(p string) (string, int64, error) { return update.FileSHA256(p) }

// Copies every file of the saves folder to <dest>\<date>. Returns the folder
// made and the number of files.
func backupSaves(src, destRoot string, now time.Time) (string, int, error) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return "", 0, errors.New("the game saves folder was not found: " + src)
	}
	dest := filepath.Join(destRoot, now.Format("2006-01-02 15-04-05"))
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if err := copyFile(filepath.Join(src, e.Name()), filepath.Join(dest, e.Name())); err != nil {
			return "", n, fmt.Errorf("save backup failed: %v", err)
		}
		n++
	}
	if n == 0 {
		return "", 0, errors.New("there is no save file to back up yet")
	}
	return dest, n, nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Newest save backup: folder name and number of files.
func lastSaveBackup(root string) (string, int) {
	entries, _ := os.ReadDir(root)
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", 0
	}
	sort.Strings(names)
	last := names[len(names)-1]
	files, _ := os.ReadDir(filepath.Join(root, last))
	return last, len(files)
}

type logSource struct {
	name string // name in the zip
	path string
}

// Puts the existing files into one zip. Returns the number of files added.
func exportLogs(dest string, sources []logSource, info string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, err
	}
	f, err := os.Create(dest)
	if err != nil {
		return 0, err
	}
	zw := zip.NewWriter(f)
	n := 0
	var werr error
	for _, s := range sources {
		in, err := os.Open(s.path)
		if err != nil {
			continue // missing log: skipped
		}
		w, err := zw.Create(s.name)
		if err == nil {
			_, err = io.Copy(w, in)
		}
		in.Close()
		if err != nil {
			werr = err
			break
		}
		n++
	}
	if werr == nil && info != "" {
		if w, err := zw.Create("info.txt"); err == nil {
			_, werr = io.WriteString(w, info)
		}
	}
	if err := zw.Close(); werr == nil {
		werr = err
	}
	if err := f.Close(); werr == nil {
		werr = err
	}
	if werr != nil {
		os.Remove(dest)
		return 0, werr
	}
	return n, nil
}

type statusLine struct {
	State string `json:"state"` // ok, warn, bad, idle
	Text  string `json:"text"`
}

// Checks that the UDP port can be opened on this PC and lists the addresses
// to give to friends. relayPort is the port used by the running relay (0 = none).
func portTest(port, relayPort int, ips []string) []statusLine {
	var out []statusLine
	if port < 1024 || port > 65535 {
		return []statusLine{{"bad", "The port must be between 1024 and 65535."}}
	}
	if port == relayPort {
		out = append(out, statusLine{"ok", fmt.Sprintf("The relay is using port %d right now.", port)})
	} else if c, err := net.ListenUDP("udp", &net.UDPAddr{Port: port}); err != nil {
		out = append(out, statusLine{"bad", fmt.Sprintf("Port %d is already used by another program on this PC.", port)})
	} else {
		c.Close()
		out = append(out, statusLine{"ok", fmt.Sprintf("Port %d is free on this PC.", port)})
	}
	var radmin, lan []string
	for _, ip := range ips {
		if strings.HasPrefix(ip, "26.") {
			radmin = append(radmin, ip)
		} else {
			lan = append(lan, ip)
		}
	}
	if len(radmin) > 0 {
		out = append(out, statusLine{"ok", "Radmin VPN address to share: " + strings.Join(radmin, ", ")})
	}
	if len(lan) > 0 {
		out = append(out, statusLine{"idle", "Local network address: " + strings.Join(lan, ", ")})
	}
	out = append(out, statusLine{"idle", "When Windows asks, allow SB COOP on private and public networks."})
	return out
}

// Sends HELLO to a host and waits for its CHALLENGE: proves the host's relay
// answers on this address and port, without a password. Works with relays
// 0.1.0 and later.
func testConnection(host string, port int, timeout time.Duration) (bool, string) {
	host = strings.TrimSpace(host)
	if host == "" {
		return false, "Enter the host address."
	}
	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return false, "This address is not valid: " + host
	}
	c, err := net.ListenUDP("udp", &net.UDPAddr{Port: 0})
	if err != nil {
		return false, "Could not open a UDP port on this PC."
	}
	defer c.Close()
	buf := make([]byte, 2048)
	deadline := time.Now().Add(timeout)
	for try := 0; try < 3 && time.Now().Before(deadline); try++ {
		c.WriteToUDP(packet(tHello, []byte("connection-test")), addr)
		c.SetReadDeadline(time.Now().Add(timeout / 3))
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				break
			}
			if from.IP.Equal(addr.IP) && from.Port == addr.Port && n >= 5 && string(buf[:4]) == magic && buf[4] == tChallenge {
				return true, fmt.Sprintf("The host at %s answered. The port is open.", addr)
			}
		}
	}
	return false, fmt.Sprintf("No answer from %s. Check the address and the port, that the host clicked Start hosting, and that the port is open (or that you are both on the same VPN).", addr)
}
