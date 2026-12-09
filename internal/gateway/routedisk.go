package gateway

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/pool"
)

// The routing log on disk: every request the gateway routed, one JSON
// line each (RouteEntry: when, the session, the model, the account, the
// result and why, how long), in <data folder>/routes/YYYY-MM-DD.jsonl by
// the local day. No request or answer content and no credential is in an
// entry. Days older than routeDays are deleted. The log in memory keeps
// only the last requests; this is what is left to look at afterwards.
//
//	GET /paddock/routes?day=2026-12-08[&session=ID]   a day's entries, newest first

// routeDays is how many days of the log are kept.
const routeDays = 7

// routeReasonMost bounds what an entry on disk says of why (an upstream's
// refusal can be long).
const routeReasonMost = 600

type routeDisk struct {
	mu  sync.Mutex
	dir string
	day string // the day f is for
	f   *os.File
}

// OpenRouteLog makes the gateway write its routing log into dir.
func (g *Gateway) OpenRouteLog(dir string) {
	g.disk.mu.Lock()
	defer g.disk.mu.Unlock()
	if g.disk.f != nil {
		g.disk.f.Close()
		g.disk.f = nil
	}
	g.disk.dir, g.disk.day = dir, ""
}

func (d *routeDisk) write(e RouteEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dir == "" {
		return
	}
	if len(e.Reason) > routeReasonMost {
		e.Reason = e.Reason[:routeReasonMost] + "…"
	}
	day := e.Time.Local().Format(time.DateOnly)
	if d.f == nil || d.day != day {
		if d.f != nil {
			d.f.Close()
			d.f = nil
		}
		if err := os.MkdirAll(d.dir, 0o700); err != nil {
			return
		}
		f, err := os.OpenFile(filepath.Join(d.dir, day+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		d.f, d.day = f, day
		d.prune(e.Time)
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	_, _ = d.f.Write(append(b, '\n'))
}

// prune deletes the days older than routeDays before now.
func (d *routeDisk) prune(now time.Time) {
	cut := now.Local().AddDate(0, 0, -routeDays).Format(time.DateOnly)
	names, _ := os.ReadDir(d.dir)
	for _, n := range names {
		day, ok := strings.CutSuffix(n.Name(), ".jsonl")
		if ok && len(day) == len(time.DateOnly) && day < cut {
			_ = os.Remove(filepath.Join(d.dir, n.Name()))
		}
	}
}

func (d *routeDisk) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f != nil {
		d.f.Close()
		d.f = nil
	}
}

// RoutesOn is a day's entries from the log on disk (day as 2006-01-02),
// newest first, held to session when it is set.
func (g *Gateway) RoutesOn(day, session string) ([]RouteEntry, error) {
	g.disk.mu.Lock()
	dir := g.disk.dir
	g.disk.mu.Unlock()
	if dir == "" {
		return nil, nil
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, day+".jsonl"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []RouteEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var e RouteEntry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if session == "" || e.Session == session {
			out = append(out, e)
		}
	}
	slices.Reverse(out)
	return out, sc.Err()
}

// today is the local day now, as the log names its files.
func today() string { return pool.Now().Local().Format(time.DateOnly) }
