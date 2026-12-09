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
// entry. Days older than routeDays are deleted, and a day stops at
// routeDayMost bytes. Entries wait in memory and go to the file together
// every routeFlush (and before the log is read or closed), so a crash
// loses at most the last routeFlush of entries. The log in memory keeps
// only the last requests; this is what is left to look at afterwards.
//
//	GET /paddock/routes?day=2026-12-08[&session=ID]   a day's entries, newest first

// routeDays is how many days of the log are kept.
const routeDays = 7

// routeReasonMost bounds what an entry on disk says of why (an upstream's
// refusal can be long).
const routeReasonMost = 600

const (
	routeDayMost = 20 << 20        // a day's file stops at this size
	routeFlush   = 2 * time.Second // how long an entry waits in memory at most
)

type routeDisk struct {
	mu    sync.Mutex
	dir   string
	day   string // the day f is for
	f     *os.File
	size  int64  // f's, with what waits in buf
	buf   []byte // entries not written yet
	timer *time.Timer
}

// OpenRouteLog makes the gateway write its routing log into dir.
func (g *Gateway) OpenRouteLog(dir string) {
	g.disk.mu.Lock()
	defer g.disk.mu.Unlock()
	g.disk.closeLocked()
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
		d.closeLocked()
		if err := os.MkdirAll(d.dir, 0o700); err != nil {
			return
		}
		f, err := os.OpenFile(filepath.Join(d.dir, day+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		d.f, d.day, d.size = f, day, 0
		if fi, err := f.Stat(); err == nil {
			d.size = fi.Size()
		}
		d.prune(e.Time)
	}
	b, err := json.Marshal(e)
	if err != nil || d.size+int64(len(b))+1 > routeDayMost {
		return
	}
	d.buf = append(append(d.buf, b...), '\n')
	d.size += int64(len(b)) + 1
	if d.timer == nil {
		d.timer = time.AfterFunc(routeFlush, d.flush)
	}
}

// flush writes the entries waiting (the timer's, and before a read).
func (d *routeDisk) flush() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.flushLocked()
}

func (d *routeDisk) flushLocked() {
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	if len(d.buf) > 0 && d.f != nil {
		_, _ = d.f.Write(d.buf)
	}
	d.buf = d.buf[:0]
}

func (d *routeDisk) closeLocked() {
	d.flushLocked()
	if d.f != nil {
		d.f.Close()
		d.f = nil
	}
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
	d.closeLocked()
}

// RoutesOn is a day's entries from the log on disk (day as 2006-01-02),
// newest first, held to session when it is set.
func (g *Gateway) RoutesOn(day, session string) ([]RouteEntry, error) {
	g.disk.mu.Lock()
	g.disk.flushLocked()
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
