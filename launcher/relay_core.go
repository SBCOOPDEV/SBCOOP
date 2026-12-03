// Network relay of the SB COOP mod (Five Nights at Freddy's: Security Breach).
//
// This is the core of the old standalone relay 0.3.0 (sbcoop-relais.exe),
// reused as is inside the launcher. Only the log messages are now in English,
// and optional additions were made, all ignored by the old standalone
// relays 0.1.0 to 0.3.0:
//   - the host also pings its clients (type 7); recent clients answer (type 8),
//     so the host can show each player's ping;
//   - the host sends the player list (type 10, "roster") to its clients;
//   - the host sends its animatronics (type 11, anims_<X>.txt written by its
//     mod) to its clients, whose relay writes them to anims_in_<X>.txt.
//
// The wire texts of REJECT stay the same as before (old relays display them).
//
// The Lua mod writes its player's position to bridge_<X>.txt (X = A or B, the
// copy of the game). The relay reads this file, sends it to the other PCs over
// direct UDP (the host opens a port, the others connect to its IP) and writes
// what it receives to net_in_<X>.txt, which the mod reads. relais_<X>.txt tells
// the mod that the relay is running (its content is read by the mod: keep it).
//
// Security: the session password is never sent in clear (HMAC-SHA256
// challenge-response, both ways), packets are limited in size and rate per
// address, and an address is ignored for 60 s after 5 wrong passwords. No
// encryption (v1 decision: between friends).
package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	magic = "SBC1"

	tHello     byte = 1
	tChallenge byte = 2
	tProof     byte = 3
	tWelcome   byte = 4
	tReject    byte = 5
	tState     byte = 6
	tPing      byte = 7
	tPong      byte = 8
	tBye       byte = 9
	tRoster    byte = 10 // launcher only: player list, host -> clients
	tAnims     byte = 11 // launcher only: the host's animatronics, host -> clients

	maxPacket     = 1200
	maxLine       = 400
	maxPlayers    = 4
	pollEvery     = 20 * time.Millisecond
	writeEvery    = 25 * time.Millisecond
	stateTimeout  = 5 * time.Second
	clientTimeout = 10 * time.Second
	helloEvery    = 2 * time.Second
	pingEvery     = time.Second
	statusEvery   = 5 * time.Second
	rosterEvery   = 2 * time.Second
	maxRatePerSec = 200
	maxFails      = 5
	banTime       = 60 * time.Second
	challengeTTL  = 10 * time.Second

	// Texts sent in REJECT packets. They are displayed as is by relays 0.1.0
	// to 0.3.0, which were in French: keep them unchanged on the wire.
	rejectWrongPassword = "mot de passe incorrect"
	rejectFull          = "partie pleine"
)

// English text of a REJECT reason, for the log and the launcher.
func rejectText(msg string) string {
	switch msg {
	case rejectWrongPassword:
		return "wrong password"
	case rejectFull:
		return "the session is full (4 players)"
	}
	return msg
}

type remoteState struct {
	line string
	at   time.Time
}

type clientInfo struct {
	addr  *net.UDPAddr
	id    byte
	name  string
	last  time.Time
	rttMs int // -1 until the client answers a ping of the host
}

type pendingAuth struct {
	nonce []byte
	at    time.Time
}

type rateCounter struct {
	second int64
	count  int
}

type rosterEntry struct {
	id     byte
	name   string
	pingMs int // -1 = unknown
}

type relay struct {
	mu       sync.Mutex
	dir      string
	inst     string
	password []byte
	name     string
	conn     *net.UDPConn
	isHost   bool
	myID     byte
	states   map[byte]*remoteState
	dirty    bool
	logFile  *os.File
	sent     uint64
	recv     uint64
	lastLine string
	seq      uint32

	lastAnims string // host: last list of animatronics sent

	// host
	clients    map[string]*clientInfo
	pending    map[string]*pendingAuth
	banned     map[string]time.Time
	fails      map[string]int
	rate       map[string]*rateCounter
	lastRoster time.Time

	// client
	hostAddr    *net.UDPAddr
	connected   bool
	lastHostMsg time.Time
	lastHello   time.Time
	nonce       []byte
	rtt         time.Duration
	rejectMsg   string
	roster      []rosterEntry // received from a launcher host

	// set at start, then read only
	port   int
	radmin string        // Radmin VPN address (26.x) of the host, if any
	sink   func(string)  // receives every log line (launcher), may be nil
	quit   chan struct{} // closed when run() ends
	ghosts int           // solo test: number of ghosts (0 = network)
	hist   []histEntry   // solo test: your recent positions

	pub status // last state published by run(), protected by mu
}

// One line of the player list shown by the launcher.
type playerView struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	PingMs int    `json:"ping"` // -1 = unknown
	You    bool   `json:"you"`
}

// Summary of the relay state (copied under mu, read from another goroutine).
type status struct {
	running   bool
	isHost    bool
	connected bool
	myID      byte
	clients   int
	remotes   int
	pingMs    int64
	sent      uint64
	recv      uint64
	rejectMsg string
	hostAddr  string
	port      int
	radmin    string
	ghosts    int  // solo test: number of ghosts
	ownSeen   bool // your game sends positions
	players   []playerView
}

func (r *relay) logf(format string, args ...interface{}) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
	fmt.Println(line)
	if r.logFile != nil {
		r.logFile.WriteString(line + "\n")
	}
	if r.sink != nil {
		r.sink(line)
	}
}

// Player list for the launcher. Called only by run().
func (r *relay) playersView() []playerView {
	var out []playerView
	switch {
	case r.ghosts > 0:
		out = append(out, playerView{ID: 1, Name: r.name, Role: "You", PingMs: -1, You: true})
		r.mu.Lock()
		for g := 1; g <= r.ghosts; g++ {
			if _, ok := r.states[byte(g+1)]; ok {
				out = append(out, playerView{ID: g + 1, Name: fmt.Sprintf("Ghost %d", g),
					Role: fmt.Sprintf("%.1f s behind", float64(g)*ghostDelay.Seconds()), PingMs: -1})
			}
		}
		r.mu.Unlock()
	case r.isHost:
		out = append(out, playerView{ID: 1, Name: r.name, Role: "Host (you)", PingMs: -1, You: true})
		for _, c := range r.clients {
			out = append(out, playerView{ID: int(c.id), Name: c.name, Role: "Client", PingMs: c.rttMs})
		}
	case r.connected:
		if len(r.roster) > 0 {
			for _, e := range r.roster {
				pv := playerView{ID: int(e.id), Name: e.name, Role: "Client", PingMs: e.pingMs}
				if e.id == 1 {
					pv.Role, pv.PingMs = "Host", int(r.rtt.Milliseconds())
				}
				if e.id == r.myID {
					pv.Role, pv.You, pv.PingMs = "Client (you)", true, -1
				}
				out = append(out, pv)
			}
		} else { // host 0.1.0 to 0.3.0: no names
			out = append(out, playerView{ID: 1, Name: "Host", Role: "Host", PingMs: int(r.rtt.Milliseconds())})
			out = append(out, playerView{ID: int(r.myID), Name: r.name, Role: "Client (you)", PingMs: -1, You: true})
			r.mu.Lock()
			for id := range r.states {
				if id != 1 && id != r.myID {
					out = append(out, playerView{ID: int(id), Name: fmt.Sprintf("Player %d", id), Role: "Client", PingMs: -1})
				}
			}
			r.mu.Unlock()
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Publishes the current state for the launcher. Called only by run().
func (r *relay) publish(running bool) {
	host := ""
	if r.hostAddr != nil {
		host = r.hostAddr.String()
	}
	var players []playerView
	if running {
		players = r.playersView()
	}
	r.mu.Lock()
	r.pub = status{
		running: running, isHost: r.isHost, connected: r.connected, myID: r.myID,
		clients: len(r.clients), remotes: len(r.states), pingMs: r.rtt.Milliseconds(),
		sent: r.sent, recv: r.recv, rejectMsg: r.rejectMsg,
		hostAddr: host, port: r.port, radmin: r.radmin,
		ghosts: r.ghosts, ownSeen: r.lastLine != "", players: players,
	}
	r.mu.Unlock()
}

// Last published state (safe from any goroutine).
func (r *relay) snapshot() status {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.pub
	s.players = append([]playerView(nil), r.pub.players...)
	return s
}

func mac(password []byte, parts ...[]byte) []byte {
	h := hmac.New(sha256.New, password)
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

func packet(t byte, payload []byte) []byte {
	b := make([]byte, 0, 5+len(payload))
	b = append(b, magic...)
	b = append(b, t)
	return append(b, payload...)
}

func (r *relay) send(addr *net.UDPAddr, t byte, payload []byte) {
	if _, err := r.conn.WriteToUDP(packet(t, payload), addr); err == nil {
		r.sent++
	}
}

// Bridge line: printable ASCII only, bounded length
func validLine(s string) bool {
	if len(s) == 0 || len(s) > maxLine {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 32 || s[i] > 126 {
			return false
		}
	}
	return true
}

func statePayload(id byte, seq uint32, line string) []byte {
	b := make([]byte, 5, 5+len(line))
	b[0] = id
	binary.BigEndian.PutUint32(b[1:5], seq)
	return append(b, line...)
}

// Roster payload: count, then per player: id, ping (uint16, 0xFFFF = unknown),
// name length, name.
func rosterPayload(entries []rosterEntry) []byte {
	b := []byte{byte(len(entries))}
	for _, e := range entries {
		p := uint16(0xFFFF)
		if e.pingMs >= 0 && e.pingMs < 0xFFFF {
			p = uint16(e.pingMs)
		}
		name := e.name
		if len(name) > 32 {
			name = name[:32]
		}
		b = append(b, e.id, byte(p>>8), byte(p), byte(len(name)))
		b = append(b, name...)
	}
	return b
}

func parseRoster(b []byte) ([]rosterEntry, bool) {
	if len(b) < 1 || int(b[0]) > maxPlayers {
		return nil, false
	}
	n, i := int(b[0]), 1
	out := make([]rosterEntry, 0, n)
	for k := 0; k < n; k++ {
		if i+4 > len(b) {
			return nil, false
		}
		id, p, l := b[i], int(b[i+1])<<8|int(b[i+2]), int(b[i+3])
		i += 4
		if id == 0 || id > maxPlayers || l > 32 || i+l > len(b) {
			return nil, false
		}
		name := string(b[i : i+l])
		i += l
		if name == "" || !validLine(name) {
			name = fmt.Sprintf("Player %d", id)
		}
		ping := p
		if p == 0xFFFF {
			ping = -1
		}
		out = append(out, rosterEntry{id: id, name: name, pingMs: ping})
	}
	return out, i == len(b)
}

// ---------------------------------------------------------------------------
// Files shared with the mod
// ---------------------------------------------------------------------------

func (r *relay) bridgePath() string { return filepath.Join(r.dir, "bridge_"+r.inst+".txt") }
func (r *relay) netInPath() string  { return filepath.Join(r.dir, "net_in_"+r.inst+".txt") }
func (r *relay) beatPath() string   { return filepath.Join(r.dir, "relais_"+r.inst+".txt") }

// Animatronics (step 3): the host's mod writes anims_<X>.txt, the relay sends
// it to the clients, whose relay writes anims_in_<X>.txt for their mod.
func (r *relay) animsPath() string   { return filepath.Join(r.dir, "anims_"+r.inst+".txt") }
func (r *relay) animsInPath() string { return filepath.Join(r.dir, "anims_in_"+r.inst+".txt") }

// A list of animatronics: "A <seq>\n", one line per animatronic, "E\n".
// Printable ASCII and line breaks only, one packet at most.
func validAnims(b []byte) bool {
	if len(b) < 6 || len(b) > maxPacket-len(magic)-1 {
		return false
	}
	if !strings.HasPrefix(string(b), "A ") || !strings.HasSuffix(string(b), "\nE\n") {
		return false
	}
	for _, c := range b {
		if c != '\n' && (c < 32 || c > 126) {
			return false
		}
	}
	return true
}

// Host: sends the list of animatronics written by the mod when it changed.
// "\r\n" line breaks (a file written in text mode on Windows) become "\n".
func (r *relay) hostSendAnims() {
	raw, err := os.ReadFile(r.animsPath())
	if err != nil {
		return
	}
	data := []byte(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	if !validAnims(data) || string(data) == r.lastAnims {
		return
	}
	r.lastAnims = string(data)
	for _, c := range r.clients {
		r.send(c.addr, tAnims, data)
	}
}

// Client: writes the host's list for the mod (temporary file, then rename).
func (r *relay) writeAnimsIn(data []byte) {
	tmp := r.animsInPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		if err := os.Rename(tmp, r.animsInPath()); err == nil {
			return
		}
		os.Remove(tmp)
	}
	os.WriteFile(r.animsInPath(), data, 0o644)
}

// Reads the first complete line of bridge_<X>.txt (the mod writes it whole
// with a final line break; without line break, the write is in progress).
func (r *relay) readOwnLine() (string, bool) {
	data, err := os.ReadFile(r.bridgePath())
	if err != nil || len(data) == 0 || data[len(data)-1] != '\n' {
		return "", false
	}
	line := strings.TrimRight(strings.SplitN(string(data), "\n", 2)[0], "\r")
	if !validLine(line) {
		return "", false
	}
	return line, true
}

// Writes net_in_<X>.txt: one line "P<id> <bridge line>" per remote player.
// Written to a temporary file then renamed; if the mod keeps the file open
// (rename refused on Windows), written directly.
func (r *relay) writeNetIn() {
	r.mu.Lock()
	if !r.dirty {
		r.mu.Unlock()
		return
	}
	r.dirty = false
	ids := make([]int, 0, len(r.states))
	for id := range r.states {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	var sb strings.Builder
	for _, id := range ids {
		sb.WriteString(fmt.Sprintf("P%d %s\n", id, r.states[byte(id)].line))
	}
	r.mu.Unlock()
	content := []byte(sb.String())
	tmp := r.netInPath() + ".tmp"
	if err := os.WriteFile(tmp, content, 0o644); err == nil {
		if err := os.Rename(tmp, r.netInPath()); err == nil {
			return
		}
		os.Remove(tmp)
	}
	os.WriteFile(r.netInPath(), content, 0o644)
}

// Heartbeat read by the mod: "<unix> hote|client|solo <players>". These words
// are part of the format the mod reads: do not translate them.
func (r *relay) writeBeat() {
	r.mu.Lock()
	role := "client"
	if r.ghosts > 0 {
		role = "solo"
	} else if r.isHost {
		role = "hote"
	}
	players := len(r.states)
	r.mu.Unlock()
	os.WriteFile(r.beatPath(), []byte(fmt.Sprintf("%d %s %d\n", time.Now().Unix(), role, players)), 0o644)
}

func (r *relay) setState(id byte, line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.states[id]
	if !ok {
		st = &remoteState{}
		r.states[id] = st
	}
	if st.line != line {
		st.line = line
		r.dirty = true
	}
	st.at = time.Now()
}

func (r *relay) expireStates() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, st := range r.states {
		if time.Since(st.at) > stateTimeout {
			delete(r.states, id)
			r.dirty = true
		}
	}
}

// ---------------------------------------------------------------------------
// Host
// ---------------------------------------------------------------------------

func ipOf(addr *net.UDPAddr) string { return addr.IP.String() }

func (r *relay) allowRate(addr *net.UDPAddr) bool {
	ip := ipOf(addr)
	now := time.Now().Unix()
	rc, ok := r.rate[ip]
	if !ok {
		rc = &rateCounter{}
		r.rate[ip] = rc
	}
	if rc.second != now {
		rc.second, rc.count = now, 0
	}
	rc.count++
	return rc.count <= maxRatePerSec
}

func (r *relay) freeID() byte {
	used := map[byte]bool{1: true}
	for _, c := range r.clients {
		used[c.id] = true
	}
	for id := byte(2); id <= maxPlayers; id++ {
		if !used[id] {
			return id
		}
	}
	return 0
}

// Removes a client and tells the other players (BYE packet with its number)
func (r *relay) removeClient(key string, c *clientInfo, why string) {
	delete(r.clients, key)
	r.mu.Lock()
	delete(r.states, c.id)
	r.dirty = true
	r.mu.Unlock()
	for _, other := range r.clients {
		r.send(other.addr, tBye, []byte{c.id})
	}
	r.logf("Player %d (%s) %s", c.id, c.name, why)
	r.sendRoster()
}

// Sends the player list to every client (ignored by relays 0.1.0 to 0.3.0).
func (r *relay) sendRoster() {
	if !r.isHost || len(r.clients) == 0 {
		return
	}
	entries := []rosterEntry{{id: 1, name: r.name, pingMs: -1}}
	for _, c := range r.clients {
		entries = append(entries, rosterEntry{id: c.id, name: c.name, pingMs: c.rttMs})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].id < entries[j].id })
	payload := rosterPayload(entries)
	for _, c := range r.clients {
		r.send(c.addr, tRoster, payload)
	}
	r.lastRoster = time.Now()
}

func (r *relay) hostHandle(addr *net.UDPAddr, t byte, payload []byte) {
	key := addr.String()
	ip := ipOf(addr)
	if until, ok := r.banned[ip]; ok {
		if time.Now().Before(until) {
			return
		}
		delete(r.banned, ip)
		r.fails[ip] = 0
	}
	if !r.allowRate(addr) {
		return
	}
	c := r.clients[key]
	switch t {
	case tHello:
		if c != nil { // already admitted: send the challenge again so it authenticates again
			r.removeClient(key, c, "is reconnecting")
		}
		nonce := make([]byte, 16)
		rand.Read(nonce)
		r.pending[key] = &pendingAuth{nonce: nonce, at: time.Now()}
		r.send(addr, tChallenge, nonce)
	case tProof:
		p := r.pending[key]
		if p == nil || time.Since(p.at) > challengeTTL || len(payload) < 32 {
			return
		}
		delete(r.pending, key)
		proof, name := payload[:32], string(payload[32:])
		if len(name) > 32 || !validLine(name) {
			name = "?"
		}
		if !hmac.Equal(proof, mac(r.password, p.nonce, []byte("client"))) {
			r.fails[ip]++
			r.logf("Wrong password from %s (%d/%d)", ip, r.fails[ip], maxFails)
			if r.fails[ip] >= maxFails {
				r.banned[ip] = time.Now().Add(banTime)
				r.logf("Address %s ignored for %d s", ip, int(banTime.Seconds()))
			}
			r.send(addr, tReject, []byte(rejectWrongPassword))
			return
		}
		id := r.freeID()
		if id == 0 {
			r.send(addr, tReject, []byte(rejectFull))
			return
		}
		r.clients[key] = &clientInfo{addr: addr, id: id, name: name, last: time.Now(), rttMs: -1}
		r.send(addr, tWelcome, append([]byte{id}, mac(r.password, p.nonce, []byte("host"))...))
		r.logf("Player %d joined: %s (%s)", id, name, ip)
		// known states of the other players, for the newcomer
		r.mu.Lock()
		for sid, st := range r.states {
			if sid != id {
				r.send(addr, tState, statePayload(sid, 0, st.line))
			}
		}
		r.mu.Unlock()
		if r.lastLine != "" {
			r.send(addr, tState, statePayload(1, r.seq, r.lastLine))
		}
		r.sendRoster()
	case tState:
		if c == nil || len(payload) < 6 {
			return
		}
		c.last = time.Now()
		id, line := payload[0], string(payload[5:])
		if id != c.id || !validLine(line) { // spoofed number or invalid line
			return
		}
		r.recv++
		r.setState(id, line)
		for k, other := range r.clients {
			if k != key {
				r.send(other.addr, tState, payload)
			}
		}
	case tPing:
		if c == nil {
			return
		}
		c.last = time.Now()
		r.send(addr, tPong, payload)
	case tPong: // answer to a ping of the host (launcher clients)
		if c == nil || len(payload) != 8 {
			return
		}
		c.last = time.Now()
		sentAt := int64(binary.BigEndian.Uint64(payload))
		if d := time.Now().UnixNano() - sentAt; d >= 0 && d < int64(10*time.Second) {
			c.rttMs = int(time.Duration(d).Milliseconds())
		}
	case tBye:
		if c != nil {
			r.removeClient(key, c, "left")
		}
	}
}

func (r *relay) hostTick() {
	for key, c := range r.clients {
		if time.Since(c.last) > clientTimeout {
			r.removeClient(key, c, "stopped answering: removed")
		}
	}
	for key, p := range r.pending {
		if time.Since(p.at) > challengeTTL {
			delete(r.pending, key)
		}
	}
	ts := make([]byte, 8)
	binary.BigEndian.PutUint64(ts, uint64(time.Now().UnixNano()))
	for _, c := range r.clients {
		r.send(c.addr, tPing, ts)
	}
	if time.Since(r.lastRoster) >= rosterEvery {
		r.sendRoster()
	}
}

func (r *relay) hostBroadcastOwn(line string) {
	r.seq++
	payload := statePayload(1, r.seq, line)
	for _, c := range r.clients {
		r.send(c.addr, tState, payload)
	}
}

// ---------------------------------------------------------------------------
// Client
// ---------------------------------------------------------------------------

func (r *relay) clientHandle(addr *net.UDPAddr, t byte, payload []byte) {
	if !addr.IP.Equal(r.hostAddr.IP) || addr.Port != r.hostAddr.Port {
		return // only the host talks to us
	}
	r.lastHostMsg = time.Now()
	switch t {
	case tChallenge:
		if len(payload) != 16 {
			return
		}
		r.nonce = append([]byte(nil), payload...)
		proof := mac(r.password, r.nonce, []byte("client"))
		r.send(r.hostAddr, tProof, append(proof, []byte(r.name)...))
	case tWelcome:
		if len(payload) != 33 || r.nonce == nil {
			return
		}
		if !hmac.Equal(payload[1:], mac(r.password, r.nonce, []byte("host"))) {
			r.logf("The host did not prove it knows the password: connection refused")
			return
		}
		if !r.connected {
			r.logf("Connected to the host. You are player %d.", payload[0])
		}
		r.myID, r.connected, r.rejectMsg = payload[0], true, ""
		if r.lastLine != "" {
			r.seq++
			r.send(r.hostAddr, tState, statePayload(r.myID, r.seq, r.lastLine))
		}
	case tReject:
		msg := rejectText(string(payload))
		if msg != r.rejectMsg {
			r.logf("Refused by the host: %s", msg)
			r.rejectMsg = msg
		}
		r.connected = false
	case tState:
		if !r.connected || len(payload) < 6 {
			return
		}
		id, line := payload[0], string(payload[5:])
		if id == r.myID || id == 0 || id > maxPlayers || !validLine(line) {
			return
		}
		r.recv++
		r.setState(id, line)
	case tBye:
		if len(payload) == 1 {
			r.mu.Lock()
			if _, ok := r.states[payload[0]]; ok {
				delete(r.states, payload[0])
				r.dirty = true
			}
			r.mu.Unlock()
			r.logf("Player %d left the session", payload[0])
		} else if len(payload) == 0 && r.connected {
			r.connected = false
			r.roster = nil
			r.mu.Lock()
			r.states = map[byte]*remoteState{}
			r.dirty = true
			r.mu.Unlock()
			os.Remove(r.animsInPath())
			r.logf("The host stopped the session. Trying again every %d s.", int(helloEvery.Seconds()))
		}
	case tPing: // ping of a launcher host: answer with the same payload
		if r.connected && len(payload) == 8 {
			r.send(r.hostAddr, tPong, payload)
		}
	case tPong:
		if len(payload) == 8 {
			sentAt := int64(binary.BigEndian.Uint64(payload))
			r.rtt = time.Duration(time.Now().UnixNano() - sentAt)
		}
	case tRoster:
		if !r.connected {
			return
		}
		if entries, ok := parseRoster(payload); ok {
			r.roster = entries
		}
	case tAnims:
		if r.connected && validAnims(payload) {
			r.writeAnimsIn(payload)
		}
	}
}

func (r *relay) clientTick() {
	if r.connected && time.Since(r.lastHostMsg) > stateTimeout {
		r.connected = false
		r.roster = nil
		r.mu.Lock()
		r.states = map[byte]*remoteState{}
		r.dirty = true
		r.mu.Unlock()
		os.Remove(r.animsInPath())
		r.logf("Connection to the host lost. Trying again every %d s.", int(helloEvery.Seconds()))
	}
	if !r.connected && time.Since(r.lastHello) >= helloEvery {
		r.lastHello = time.Now()
		r.nonce = nil
		r.send(r.hostAddr, tHello, []byte(r.name))
	}
	if r.connected {
		ts := make([]byte, 8)
		binary.BigEndian.PutUint64(ts, uint64(time.Now().UnixNano()))
		r.send(r.hostAddr, tPing, ts)
	}
}

// ---------------------------------------------------------------------------
// Loops
// ---------------------------------------------------------------------------

type incoming struct {
	addr    *net.UDPAddr
	t       byte
	payload []byte
}

func (r *relay) readLoop(out chan<- incoming) {
	buf := make([]byte, 2048)
	for {
		n, addr, err := r.conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			if strings.Contains(err.Error(), "use of closed") {
				return
			}
			continue // on Windows, an ICMP "port unreachable" shows up here
		}
		if n < 5 || n > maxPacket || string(buf[:4]) != magic {
			continue
		}
		p := make([]byte, n-5)
		copy(p, buf[5:n])
		select {
		case out <- incoming{addr: addr, t: buf[4], payload: p}:
		case <-r.quit: // run() ended: nobody will read any more
			return
		}
	}
}

// Main loop; ends (clean stop, BYE sent) when stop is closed.
func (r *relay) run(stop <-chan struct{}) {
	r.quit = make(chan struct{})
	defer close(r.quit)
	in := make(chan incoming, 256)
	if r.conn != nil { // no network in solo test
		go r.readLoop(in)
	}
	poll := time.NewTicker(pollEvery)
	write := time.NewTicker(writeEvery)
	slow := time.NewTicker(pingEvery)
	status := time.NewTicker(statusEvery)
	defer poll.Stop()
	defer write.Stop()
	defer slow.Stop()
	defer status.Stop()
	r.writeBeat()
	if !r.isHost && r.ghosts == 0 {
		r.clientTick()
	}
	r.publish(true)
	for {
		select {
		case <-stop:
			r.shutdown()
			r.publish(false)
			return
		case m := <-in:
			if r.isHost {
				r.hostHandle(m.addr, m.t, m.payload)
			} else {
				r.clientHandle(m.addr, m.t, m.payload)
			}
		case <-poll.C:
			if line, ok := r.readOwnLine(); ok && line != r.lastLine {
				r.lastLine = line
				if r.ghosts > 0 {
					r.ghostRecord(line, time.Now())
				} else if r.isHost {
					r.hostBroadcastOwn(line)
				} else if r.connected {
					r.seq++
					r.send(r.hostAddr, tState, statePayload(r.myID, r.seq, line))
				}
			}
			if r.isHost && r.ghosts == 0 && len(r.clients) > 0 {
				r.hostSendAnims()
			}
		case <-write.C:
			if r.ghosts > 0 {
				r.ghostReplay(time.Now())
			}
			r.writeNetIn()
			r.publish(true)
		case <-slow.C:
			r.writeBeat()
			r.expireStates()
			if r.ghosts > 0 {
				// solo test: nothing to do on the network
			} else if r.isHost {
				r.hostTick()
			} else {
				r.clientTick()
			}
		case <-status.C:
			r.printStatus()
		}
	}
}

func (r *relay) printStatus() {
	r.mu.Lock()
	n := len(r.states)
	r.mu.Unlock()
	if r.ghosts > 0 {
		own := "waiting (start the game and load a save)"
		if r.lastLine != "" {
			own = "received"
		}
		r.logf("Status: solo test, %d ghost(s) shown | positions from your game: %s", n, own)
	} else if r.isHost {
		r.logf("Status: %d player(s) connected, %d remote position(s) | sent %d, received %d",
			len(r.clients), n, r.sent, r.recv)
	} else if r.connected {
		r.logf("Status: connected (player %d), %d remote position(s) | sent %d, received %d | ping %d ms",
			r.myID, n, r.sent, r.recv, r.rtt.Milliseconds())
	} else {
		r.logf("Status: waiting for the host %s", r.hostAddr)
	}
}

func (r *relay) shutdown() {
	if r.isHost {
		for _, c := range r.clients {
			r.send(c.addr, tBye, nil)
		}
	} else if r.connected {
		r.send(r.hostAddr, tBye, nil)
	}
	os.Remove(r.beatPath())
	os.Remove(r.netInPath())
	if !r.isHost {
		os.Remove(r.animsInPath())
	}
	r.logf("Relay stopped.")
	if r.conn != nil {
		r.conn.Close()
	}
	if r.logFile != nil {
		r.logFile.Close()
		r.logFile = nil
	}
}

// ---------------------------------------------------------------------------
// Start
// ---------------------------------------------------------------------------

// Settings of a relay session (console or launcher).
type config struct {
	host     bool
	hostAddr string // host address (client only)
	port     int
	password string
	inst     string // "A" or "B"
	dir      string // mod folder
	name     string
	ghosts   int // solo test: 1 to 3 ghosts, no network (0 = network)
}

// Checks and completes the settings. Error messages are for the player.
func (c *config) normalize() error {
	if c.ghosts < 0 || c.ghosts > maxGhosts {
		return fmt.Errorf("invalid number of ghost players: 1 to %d", maxGhosts)
	}
	if c.ghosts > 0 {
		c.host = false
		return c.normalizeLocal()
	}
	if c.port == 0 {
		c.port = 7777
	}
	if c.port < 1024 || c.port > 65535 {
		return errors.New("the port must be between 1024 and 65535")
	}
	if !c.host {
		c.hostAddr = strings.TrimSpace(c.hostAddr)
		if c.hostAddr == "" {
			return errors.New("enter the host address")
		}
	}
	if len(c.password) < 4 {
		return errors.New("the password needs at least 4 characters")
	}
	return c.normalizeLocal()
}

// Settings shared by network and solo test: game copy, folder, name.
func (c *config) normalizeLocal() error {
	c.inst = strings.ToUpper(strings.TrimSpace(c.inst))
	if c.inst == "" {
		c.inst = "A"
	}
	if c.inst != "A" && c.inst != "B" {
		return errors.New("the game copy must be A or B")
	}
	if c.dir == "" {
		c.dir = exeDir()
	}
	if _, err := os.Stat(filepath.Join(c.dir, "Scripts", "main.lua")); err != nil {
		return errors.New("the SB COOP mod is not installed in this folder (Scripts\\main.lua not found): " + c.dir)
	}
	c.name = strings.TrimSpace(c.name)
	if c.name == "" {
		c.name = defaultName()
	} else if len(c.name) > 32 || !validLine(c.name) {
		return errors.New("use 32 plain letters or numbers at most for your name, without accents")
	}
	return nil
}

func defaultName() string {
	nm, _ := os.Hostname()
	if len(nm) > 32 {
		nm = nm[:32]
	}
	if !validLine(nm) {
		nm = "player"
	}
	return nm
}

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// Prepares the relay: log, UDP port, start messages. run() must be called
// next. sink receives the log lines (nil in console).
func startRelay(c config, sink func(string)) (*relay, error) {
	if err := c.normalize(); err != nil {
		return nil, err
	}
	r := &relay{
		dir: c.dir, inst: c.inst, password: []byte(c.password), name: c.name, isHost: c.host,
		port: c.port, sink: sink, ghosts: c.ghosts,
		states: map[byte]*remoteState{}, clients: map[string]*clientInfo{},
		pending: map[string]*pendingAuth{}, banned: map[string]time.Time{},
		fails: map[string]int{}, rate: map[string]*rateCounter{},
	}
	if f, err := os.OpenFile(filepath.Join(c.dir, "relais_log_"+c.inst+".txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		r.logFile = f
	}
	fail := func(err error) (*relay, error) {
		if r.logFile != nil {
			r.logFile.Close()
		}
		return nil, err
	}
	r.logf("==== SB COOP launcher %s (relay), game copy %s, folder %s", launcherVersion, c.inst, c.dir)

	if c.ghosts > 0 {
		r.logf("Solo test: %d ghost player(s) replay your moves, each 1.5 s later than the one before "+
			"and moved %.0f units aside. No network, no password.", c.ghosts, ghostOffset)
		return r, nil
	}
	var err error
	if c.host {
		r.myID = 1
		r.conn, err = net.ListenUDP("udp", &net.UDPAddr{Port: c.port})
		if err != nil {
			return fail(fmt.Errorf("could not open UDP port %d: %v", c.port, err))
		}
		r.logf("Host: listening on UDP port %d. Give the other players your address, this port and the password.", c.port)
		for _, a := range localIPs() {
			if strings.HasPrefix(a, "26.") {
				if r.radmin == "" {
					r.radmin = a
				}
				r.logf("  Radmin VPN address: %s  <- give this one to your friends if you use Radmin", a)
			} else {
				r.logf("  Address on your local network: %s", a)
			}
		}
		r.logf("  To play over the internet, give your public IP address and open UDP port %d on your router.", c.port)
	} else {
		ra, err2 := net.ResolveUDPAddr("udp", net.JoinHostPort(c.hostAddr, strconv.Itoa(c.port)))
		if err2 != nil {
			return fail(fmt.Errorf("invalid host address (%s): %v", c.hostAddr, err2))
		}
		r.hostAddr = ra
		r.conn, err = net.ListenUDP("udp", &net.UDPAddr{Port: 0})
		if err != nil {
			return fail(fmt.Errorf("could not open a local UDP port: %v", err))
		}
		r.logf("Client: connecting to %s ...", ra)
	}
	return r, nil
}

func localIPs() []string {
	var out []string
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
			out = append(out, ipn.IP.String())
		}
	}
	return out
}
