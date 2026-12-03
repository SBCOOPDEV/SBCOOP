package main

// In-process tests of the relay core as the launcher uses it: log sent to the
// launcher (sink), state read from another goroutine (snapshot), stop through a
// channel with BYE, restart on the same port, player list (names, pings).
// Run with -race.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func modDir(t *testing.T) string {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "Scripts"), 0o755)
	os.WriteFile(filepath.Join(d, "Scripts", "main.lua"), []byte("-- fake mod\n"), 0o644)
	return d
}

func bridgeLine(seq int, x string) string {
	return strings.Join([]string{strconv.Itoa(seq), "G", x, "100.0 90.0 0.0 90.0 150.0 0.0 0 - - - - - - - -"}, " ")
}

func waitFor(t *testing.T, what string, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

type session struct {
	r    *relay
	logs *logBuffer
	stop chan struct{}
	done chan struct{}
}

func (s *session) lines() []string {
	var out []string
	for _, e := range s.logs.entries() {
		out = append(out, e[1])
	}
	return out
}

func launch(t *testing.T, c config) *session {
	t.Helper()
	s := &session{logs: newLogBuffer(500), stop: make(chan struct{}), done: make(chan struct{})}
	r, err := startRelay(c, s.logs.add)
	if err != nil {
		t.Fatalf("startRelay: %v", err)
	}
	s.r = r
	go func() { defer close(s.done); r.run(s.stop) }()
	return s
}

func (s *session) halt(t *testing.T) []string {
	t.Helper()
	close(s.stop)
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
		t.Fatal("the relay does not stop")
	}
	return s.lines()
}

func contains(lines []string, sub string) bool {
	for _, l := range lines {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func findPlayer(ps []playerView, id int) *playerView {
	for i := range ps {
		if ps[i].ID == id {
			return &ps[i]
		}
	}
	return nil
}

func TestLauncherLikeSession(t *testing.T) {
	d := modDir(t)
	os.WriteFile(filepath.Join(d, "bridge_A.txt"), []byte(bridgeLine(1, "10.0")+"\n"), 0o644)
	os.WriteFile(filepath.Join(d, "bridge_B.txt"), []byte(bridgeLine(1, "20.0")+"\n"), 0o644)

	host := launch(t, config{host: true, port: 17790, password: "secret", inst: "A", dir: d, name: "hostname"})
	client := launch(t, config{hostAddr: "127.0.0.1", port: 17790, password: "secret", inst: "B", dir: d, name: "clientname"})

	// the launcher reads the state while the relay runs (race detection with -race)
	var wg sync.WaitGroup
	quit := make(chan struct{})
	for _, s := range []*session{host, client} {
		wg.Add(1)
		go func(s *session) {
			defer wg.Done()
			for {
				select {
				case <-quit:
					return
				default:
					_ = s.r.snapshot()
					_ = s.logs.entries()
					time.Sleep(time.Millisecond)
				}
			}
		}(s)
	}

	waitFor(t, "connection and positions exchanged", 4*time.Second, func() bool {
		h, c := host.r.snapshot(), client.r.snapshot()
		return h.running && h.clients == 1 && h.remotes == 1 && c.connected && c.myID == 2 && c.remotes == 1
	})
	// player list: names from the roster, pings both ways (host pings its clients)
	waitFor(t, "player list with names and pings", 4*time.Second, func() bool {
		hp, cp := host.r.snapshot().players, client.r.snapshot().players
		hc, ch, cme := findPlayer(hp, 2), findPlayer(cp, 1), findPlayer(cp, 2)
		return len(hp) == 2 && len(cp) == 2 && hc != nil && hc.Name == "clientname" && hc.PingMs >= 0 &&
			ch != nil && ch.Name == "hostname" && ch.Role == "Host" && ch.PingMs >= 0 && cme != nil && cme.You
	})

	// the client stops: the host removes it at once (BYE)
	t0 := time.Now()
	client.halt(t)
	waitFor(t, "client removed by the host", 1500*time.Millisecond, func() bool {
		h := host.r.snapshot()
		return h.clients == 0 && h.remotes == 0 && len(h.players) == 1
	})
	if time.Since(t0) > 1500*time.Millisecond {
		t.Fatal("removal too slow")
	}
	if _, err := os.Stat(filepath.Join(d, "relais_B.txt")); !os.IsNotExist(err) {
		t.Fatal("relais_B.txt not deleted at stop")
	}
	if client.r.snapshot().running {
		t.Fatal("state still 'running' after stop")
	}

	close(quit)
	wg.Wait()

	hl := host.halt(t)
	if !contains(hl, "Player 2 (clientname) left") {
		t.Fatalf("host log without player 2 leaving: %v", hl)
	}
	if !contains(hl, "Relay stopped.") {
		t.Fatal("host log without 'Relay stopped.'")
	}

	// restart on the same port (Start after Stop in the same launcher)
	host2 := launch(t, config{host: true, port: 17790, password: "secret", inst: "A", dir: d, name: "hostname"})
	waitFor(t, "restart published", 2*time.Second, func() bool { return host2.r.snapshot().running })
	host2.halt(t)

	// the log file is closed and complete; heartbeat words unchanged for the mod
	data, _ := os.ReadFile(filepath.Join(d, "relais_log_A.txt"))
	if strings.Count(string(data), "==== SB COOP launcher "+launcherVersion) != 2 {
		t.Fatalf("relais_log_A.txt: 2 starts expected\n%s", data)
	}
}

func TestHeartbeatWordsForTheMod(t *testing.T) {
	d := modDir(t)
	s := launch(t, config{host: true, port: 17793, password: "secret", inst: "A", dir: d})
	waitFor(t, "heartbeat", 2*time.Second, func() bool {
		b, _ := os.ReadFile(filepath.Join(d, "relais_A.txt"))
		f := strings.Fields(string(b))
		return len(f) == 3 && f[1] == "hote" && f[2] == "0"
	})
	s.halt(t)
}

func TestWrongPasswordShownInStatus(t *testing.T) {
	d := modDir(t)
	host := launch(t, config{host: true, port: 17791, password: "secret", dir: d})
	client := launch(t, config{hostAddr: "127.0.0.1", port: 17791, password: "wrong!", inst: "B", dir: d})
	waitFor(t, "refusal shown", 4*time.Second, func() bool {
		return client.r.snapshot().rejectMsg == "wrong password"
	})
	cl := client.halt(t)
	if !contains(cl, "Refused by the host: wrong password") {
		t.Fatalf("client log: %v", cl)
	}
	hl := host.halt(t)
	if !contains(hl, "Wrong password from 127.0.0.1") {
		t.Fatalf("host log: %v", hl)
	}
}

func TestConfigErrors(t *testing.T) {
	d := modDir(t)
	cases := []struct {
		c    config
		want string
	}{
		{config{host: true, port: 80, password: "secret", dir: d}, "between 1024 and 65535"},
		{config{host: true, port: -1, password: "secret", dir: d}, "between 1024 and 65535"},
		{config{host: true, password: "abc", dir: d}, "at least 4 characters"},
		{config{hostAddr: "  ", password: "secret", dir: d}, "enter the host address"},
		{config{host: true, password: "secret", inst: "C", dir: d}, "must be A or B"},
		{config{host: true, password: "secret", dir: t.TempDir()}, "mod is not installed"},
		{config{host: true, password: "secret", dir: d, name: "Léo"}, "32 plain letters"},
		{config{ghosts: 4, dir: d}, "invalid number of ghost players"},
		{config{ghosts: 1, dir: t.TempDir()}, "mod is not installed"},
	}
	for _, tc := range cases {
		c := tc.c
		if err := c.normalize(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: error %v, expected %q", tc.c, err, tc.want)
		}
	}
	ok := config{host: true, password: "secret", inst: "b", dir: d}
	if err := ok.normalize(); err != nil || ok.port != 7777 || ok.inst != "B" || ok.name == "" {
		t.Fatalf("normalize: %v %+v", err, ok)
	}
	// port already used: clean error, no crash
	h := launch(t, config{host: true, port: 17792, password: "secret", dir: d})
	if _, err := startRelay(config{host: true, port: 17792, password: "secret", inst: "B", dir: d}, nil); err == nil ||
		!strings.Contains(err.Error(), "could not open UDP port 17792") {
		t.Fatalf("port already used: %v", err)
	}
	h.halt(t)
}

func TestRosterPayload(t *testing.T) {
	in := []rosterEntry{{1, "Alex", -1}, {2, "Lucas", 24}, {4, "Ines", 61}}
	out, ok := parseRoster(rosterPayload(in))
	if !ok || len(out) != 3 || out[0] != in[0] || out[1] != in[1] || out[2] != in[2] {
		t.Fatalf("round trip: %v %v", out, ok)
	}
	bad := [][]byte{nil, {5}, {1, 2, 0, 0}, {1, 9, 0, 0, 1, 'x'}, {1, 2, 0, 0, 3, 'a'}, append(rosterPayload(in), 0)}
	for _, b := range bad {
		if _, ok := parseRoster(b); ok {
			t.Errorf("accepted %v", b)
		}
	}
	// names that are not plain text are replaced
	if out, ok := parseRoster([]byte{1, 3, 0, 5, 2, 0xC3, 0xA9}); !ok || out[0].name != "Player 3" || out[0].pingMs != 5 {
		t.Fatalf("bad name: %v %v", out, ok)
	}
}

func TestLogBuffer(t *testing.T) {
	b := newLogBuffer(5)
	for i := 0; i < 12; i++ {
		b.add("[12:00:0" + strconv.Itoa(i%10) + "] line " + strconv.Itoa(i))
	}
	b.add("[12:00:59] Wrong password from 1.2.3.4 (1/5)")
	b.add("no time")
	e := b.entries()
	if len(e) != 5 || e[0][1] != "line 9" || e[3][0] != "12:00:59" || e[3][2] != "w" || e[4][0] != "" || e[4][1] != "no time" {
		t.Fatalf("entries: %v", e)
	}
}

func TestShiftLine(t *testing.T) {
	in := "12 G 100.0 50.0 90.0 45.0 90.0 0.0 0.0 0 - - - - - - - -"
	out, ok := shiftLine(in, 120)
	if !ok || out != "12 G 220.0 50.0 90.0 45.0 90.0 0.0 0.0 0 - - - - - - - -" {
		t.Fatalf("without Freddy: %q %v", out, ok)
	}
	in = "13 F 10.5 0.0 150.0 0.0 150.0 300.0 0.0 0 10.5 0.0 150.0 0.0 150.0 300.0 0.0 0"
	out, ok = shiftLine(in, 240)
	f := strings.Fields(out)
	if !ok || f[2] != "250.5" || f[10] != "250.5" || len(f) != 18 {
		t.Fatalf("with Freddy: %q %v", out, ok)
	}
	if _, ok := shiftLine("1 G 2", 120); ok {
		t.Fatal("incomplete line accepted")
	}
	if _, ok := shiftLine("1 G x 0 0 0 0 0 0 0 - - - - - - - -", 120); ok {
		t.Fatal("unreadable X accepted")
	}
}

func TestGhostReplayTiming(t *testing.T) {
	r := &relay{ghosts: 3, states: map[byte]*remoteState{}}
	t0 := time.Unix(1000, 0)
	line := func(k int) string {
		return strconv.Itoa(k) + " G " + strconv.Itoa(100*k) + ".0 0.0 90.0 0.0 90.0 0.0 0.0 0 - - - - - - - -"
	}
	// not enough history yet: no ghost
	r.ghostRecord(line(0), t0)
	r.ghostReplay(t0.Add(time.Second))
	if len(r.states) != 0 {
		t.Fatalf("ghost shown too early: %d", len(r.states))
	}
	for k := 1; k <= 60; k++ { // 6 s of moves, 10 positions per second
		r.ghostRecord(line(k), t0.Add(time.Duration(k)*100*time.Millisecond))
	}
	r.ghostReplay(t0.Add(6 * time.Second))
	want := map[byte]string{2: "4620.0", 3: "3240.0", 4: "1860.0"} // 4500+120, 3000+240, 1500+360
	for id, x := range want {
		st := r.states[id]
		if st == nil || strings.Fields(st.line)[2] != x {
			t.Fatalf("ghost %d: %+v, expected X=%s", id, st, x)
		}
	}
	// bounded history: 3 x 1.5 s + 1 s, plus one entry
	if n := len(r.hist); n < 55 || n > 57 {
		t.Fatalf("history of %d entries", n)
	}
}

func TestGhostSession(t *testing.T) {
	d := modDir(t)
	s := launch(t, config{ghosts: 2, inst: "A", dir: d, name: "Max"})
	waitFor(t, "start published", time.Second, func() bool { return s.r.snapshot().running })
	if st := s.r.snapshot(); st.ghosts != 2 || st.ownSeen {
		t.Fatalf("before the game: %+v", st)
	}
	stop := time.Now().Add(3500 * time.Millisecond)
	for k := 1; time.Now().Before(stop); k++ {
		os.WriteFile(filepath.Join(d, "bridge_A.txt"),
			[]byte(strconv.Itoa(k)+" G "+strconv.Itoa(10*k)+".0 0.0 90.0 0.0 90.0 0.0 0.0 0 - - - - - - - -\n"), 0o644)
		time.Sleep(50 * time.Millisecond)
	}
	data, _ := os.ReadFile(filepath.Join(d, "net_in_A.txt"))
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "P2 ") || !strings.HasPrefix(lines[1], "P3 ") {
		t.Fatalf("net_in_A.txt: %q", data)
	}
	beat, _ := os.ReadFile(filepath.Join(d, "relais_A.txt"))
	if f := strings.Fields(string(beat)); len(f) < 2 || f[1] != "solo" {
		t.Fatalf("heartbeat: %q", beat)
	}
	st := s.r.snapshot()
	if !st.ownSeen || st.remotes != 2 || len(st.players) != 3 || st.players[1].Name != "Ghost 1" || st.players[0].Name != "Max" {
		t.Fatalf("state: %+v", st)
	}
	s.halt(t)
	if _, err := os.Stat(filepath.Join(d, "net_in_A.txt")); !os.IsNotExist(err) {
		t.Fatal("net_in_A.txt not deleted")
	}
}

// Step 3: the host's mod writes anims_A.txt; the client's relay writes the same
// list to anims_in_B.txt, follows its changes, ignores an invalid list, and
// removes the file when it stops.
func TestAnimatronicsForwarded(t *testing.T) {
	d := modDir(t)
	os.WriteFile(filepath.Join(d, "bridge_A.txt"), []byte(bridgeLine(1, "10.0")+"\n"), 0o644)
	os.WriteFile(filepath.Join(d, "bridge_B.txt"), []byte(bridgeLine(1, "20.0")+"\n"), 0o644)
	list := func(seq int, x string) string {
		return fmt.Sprintf("A %d\n1 0 VC %s 300.0 0.0 -90.0 500.0 0.0\nE\n", seq, x)
	}
	os.WriteFile(filepath.Join(d, "anims_A.txt"), []byte(list(1, "1200.0")), 0o644)

	host := launch(t, config{host: true, port: 17792, password: "secret", inst: "A", dir: d, name: "h"})
	client := launch(t, config{hostAddr: "127.0.0.1", port: 17792, password: "secret", inst: "B", dir: d, name: "c"})
	in := filepath.Join(d, "anims_in_B.txt")
	read := func() string { b, _ := os.ReadFile(in); return string(b) }

	waitFor(t, "first list on the client", 4*time.Second, func() bool { return read() == list(1, "1200.0") })
	os.WriteFile(filepath.Join(d, "anims_A.txt"), []byte(list(2, "1250.0")), 0o644)
	waitFor(t, "changed list on the client", 2*time.Second, func() bool { return read() == list(2, "1250.0") })

	// written in text mode on Windows ("\r\n"): sent with "\n" (test in the game of 03/12)
	os.WriteFile(filepath.Join(d, "anims_A.txt"), []byte(strings.ReplaceAll(list(5, "1260.0"), "\n", "\r\n")), 0o644)
	waitFor(t, "\\r\\n list on the client, with \\n", 2*time.Second, func() bool { return read() == list(5, "1260.0") })
	os.WriteFile(filepath.Join(d, "anims_A.txt"), []byte(list(2, "1250.0")), 0o644)
	waitFor(t, "list back", 2*time.Second, func() bool { return read() == list(2, "1250.0") })

	// a list being written (no "E" yet) or with control characters is not sent
	os.WriteFile(filepath.Join(d, "anims_A.txt"), []byte("A 3\n1 0 V 1300.0"), 0o644)
	time.Sleep(300 * time.Millisecond)
	os.WriteFile(filepath.Join(d, "anims_A.txt"), []byte("A 4\n1 0 V\x01 1.0\nE\n"), 0o644)
	time.Sleep(300 * time.Millisecond)
	if read() != list(2, "1250.0") {
		t.Fatalf("invalid list forwarded: %q", read())
	}

	client.halt(t)
	if _, err := os.Stat(in); !os.IsNotExist(err) {
		t.Fatal("anims_in_B.txt not removed when the client stops")
	}
	host.halt(t)
	if _, err := os.Stat(filepath.Join(d, "anims_A.txt")); err != nil {
		t.Fatal("the host's relay must not remove the mod's anims_A.txt")
	}
}

func TestValidAnims(t *testing.T) {
	for in, want := range map[string]bool{
		"A 1\nE\n": true,
		"A 7\n1 0 V 1.0 2.0 3.0 4.0 5.0 6.0\nE\n": true,
		"A 1\n1 0 V":     false,
		"B 1\nE\n":       false,
		"A 1\n\x02\nE\n": false,
		"A 1\n" + strings.Repeat("x", maxPacket) + "\nE\n": false,
	} {
		if validAnims([]byte(in)) != want {
			t.Errorf("validAnims(%q) != %v", in, want)
		}
	}
}
