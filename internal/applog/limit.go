package applog

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

// What keeps the log small: a record repeated within RepeatWindow is
// written once and then counted, and a rate cap (a token bucket) drops
// what comes faster than it, saying so once it lets records through again.

// lim is this process's repeat counter and rate cap.
var lim = limiter{seen: map[string]*repeat{}}

type limiter struct {
	mu      sync.Mutex
	seen    map[string]*repeat // by key: the records written in their window
	sweep   *time.Timer        // set while a count waits to be said
	tokens  float64
	last    time.Time
	dropped int
}

// repeat is a record written at first, and how often it came since.
type repeat struct {
	first time.Time
	n     int
	level slog.Level
	msg   string
}

// seenMost bounds the records remembered.
const seenMost = 512

// plain writes the counts and the drops themselves, past the limiter.
var plain slog.Handler = slog.NewTextHandler(writer{}, &slog.HandlerOptions{Level: &std.level, ReplaceAttr: drop})

// reset forgets every count (a new Start).
func (l *limiter) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sweep != nil {
		l.sweep.Stop()
		l.sweep = nil
	}
	l.seen, l.tokens, l.last, l.dropped = map[string]*repeat{}, 0, time.Time{}, 0
}

// key is what makes two records the same: the level, the message and the
// attributes, but an error's text and times (an error that repeats
// rarely says it in the same words).
func key(r slog.Record) string {
	var b strings.Builder
	b.WriteString(r.Level.String())
	b.WriteByte(0)
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		switch strings.ToLower(a.Key) {
		case "err", "error":
			return true
		}
		v := a.Value.Resolve()
		if k := v.Kind(); k == slog.KindTime || k == slog.KindDuration {
			return true
		}
		b.WriteByte(0)
		b.WriteString(a.Key)
		b.WriteByte('=')
		b.WriteString(v.String())
		return true
	})
	return b.String()
}

// repeated reports whether r was written within its window: it is then
// counted, not written. The count of a window that ended is said first.
func (l *limiter) repeated(r slog.Record) bool {
	k, now := key(r), r.Time
	if now.IsZero() {
		now = time.Now()
	}
	l.mu.Lock()
	e := l.seen[k]
	if e != nil && now.Sub(e.first) < RepeatWindow {
		e.n++
		l.armLocked(e.first.Add(RepeatWindow).Sub(now))
		l.mu.Unlock()
		return true
	}
	var said []repeat
	if e != nil && e.n > 0 {
		said = append(said, *e)
	}
	if len(l.seen) >= seenMost {
		said = append(said, l.expireLocked(now, true)...)
	}
	l.seen[k] = &repeat{first: now, level: r.Level, msg: r.Message}
	l.mu.Unlock()
	say(said)
	return false
}

// expireLocked forgets the records whose window ended (all of them with
// all) and returns those that came again in it.
func (l *limiter) expireLocked(now time.Time, all bool) []repeat {
	var said []repeat
	for k, e := range l.seen {
		if all || now.Sub(e.first) >= RepeatWindow {
			if e.n > 0 {
				said = append(said, *e)
			}
			delete(l.seen, k)
		}
	}
	return said
}

// armLocked makes sure a count is said within d.
func (l *limiter) armLocked(d time.Duration) {
	if l.sweep == nil {
		l.sweep = time.AfterFunc(max(d, time.Second), l.sweepNow)
	}
}

// sweepNow says the counts whose window ended, and waits for the next.
func (l *limiter) sweepNow() {
	now := time.Now()
	l.mu.Lock()
	l.sweep = nil
	said := l.expireLocked(now, false)
	var next time.Duration
	for _, e := range l.seen {
		if e.n > 0 {
			if d := e.first.Add(RepeatWindow).Sub(now); next == 0 || d < next {
				next = d
			}
		}
	}
	if next > 0 {
		l.armLocked(next)
	}
	l.mu.Unlock()
	say(said)
}

// say writes how often each record came again.
func say(rs []repeat) {
	for _, e := range rs {
		r := slog.NewRecord(time.Now(), e.level, e.msg, 0)
		r.AddAttrs(slog.Int("repeated", e.n), slog.Duration("in", RepeatWindow))
		if plain.Enabled(context.Background(), e.level) {
			_ = plain.Handle(context.Background(), r)
		}
	}
}

// take reports whether the rate cap lets a record at now through. After
// records were dropped, the first one through is preceded by how many.
func (l *limiter) take(now time.Time) bool {
	rate, burst := rateNormal, burstNormal
	if std.level.Level() <= slog.LevelDebug {
		rate, burst = rateVerbose, burstVerbose
	}
	l.mu.Lock()
	if l.last.IsZero() {
		l.tokens = burst
	} else if d := now.Sub(l.last); d > 0 {
		l.tokens = min(burst, l.tokens+d.Seconds()*rate)
	}
	if now.After(l.last) {
		l.last = now
	}
	if l.tokens < 1 {
		l.dropped++
		l.mu.Unlock()
		return false
	}
	l.tokens--
	dropped := l.dropped
	l.dropped = 0
	l.mu.Unlock()
	if dropped > 0 {
		r := slog.NewRecord(now, slog.LevelWarn, "log records dropped", 0)
		r.AddAttrs(slog.Int("dropped", dropped), slog.String("why", "over the log's rate cap"))
		_ = plain.Handle(context.Background(), r)
	}
	return true
}

// PlainLogMost is how big a plain log file (agentd.log, update.log: the
// output of a process that is not the app's own logger) may be before it is
// rotated.
const PlainLogMost = 5 << 20

// RotateFile moves a plain log that has grown past most to path+".1"
// (the one before it goes), so the next open starts a small one: at most
// two files, 2*most. A process that has the old file open goes on writing to
// it as ".1" until it ends. Nothing happens when the file is small or missing.
func RotateFile(path string, most int64) {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= most {
		return
	}
	_ = os.Remove(path + ".1")
	_ = os.Rename(path, path+".1")
}
