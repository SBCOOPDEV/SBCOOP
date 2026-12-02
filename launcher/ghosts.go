package main

// Solo test mode: no network. The relay reads the positions of your game
// (bridge_<X>.txt) and makes up to 3 ghost players (players 2, 3 and 4) appear
// in net_in_<X>.txt. Each ghost replays your moves 1.5 s later than the
// previous one, shifted by 120 units on X (your Freddy too), to test several
// puppets with a single game window.

import (
	"strconv"
	"strings"
	"time"
)

const (
	maxGhosts   = 3
	ghostDelay  = 1500 * time.Millisecond
	ghostOffset = 120.0
)

type histEntry struct {
	t    time.Time
	line string
}

// Keeps the history of your positions, just long enough for the last ghost.
func (r *relay) ghostRecord(line string, now time.Time) {
	r.hist = append(r.hist, histEntry{t: now, line: line})
	cutoff := now.Add(-time.Duration(r.ghosts)*ghostDelay - time.Second)
	// always keep the last entry older than the limit
	i := 0
	for i+1 < len(r.hist) && !r.hist[i+1].t.After(cutoff) {
		i++
	}
	if i > 0 {
		r.hist = append(r.hist[:0:0], r.hist[i:]...)
	}
}

// Updates each ghost with your position from 1.5 s × its rank ago.
func (r *relay) ghostReplay(now time.Time) {
	for g := 1; g <= r.ghosts; g++ {
		target := now.Add(-time.Duration(g) * ghostDelay)
		idx := -1
		for i := len(r.hist) - 1; i >= 0; i-- {
			if !r.hist[i].t.After(target) {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue // history still too short for this ghost
		}
		if line, ok := shiftLine(r.hist[idx].line, ghostOffset*float64(g)); ok {
			r.setState(byte(g+1), line)
		}
	}
}

// Shifts X of the player and X of their Freddy (if known) by dx units.
func shiftLine(line string, dx float64) (string, bool) {
	f := strings.Fields(line)
	if len(f) < 18 {
		return "", false
	}
	for _, i := range []int{2, 10} {
		if f[i] == "-" {
			continue
		}
		v, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return "", false
		}
		f[i] = strconv.FormatFloat(v+dx, 'f', 1, 64)
	}
	out := strings.Join(f, " ")
	return out, validLine(out)
}
