package applog

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"
)

// Line is one record of the log.
type Line struct {
	Time  time.Time
	Level slog.Level
	Text  string // as written, without its newline
}

// parse reads a record's time and level; a line that is not a record (a
// crash's trace) has neither and is kept with the record before it.
func parse(s string) (Line, bool) {
	l := Line{Text: s}
	rest, ok := strings.CutPrefix(s, "time=")
	if !ok {
		return l, false
	}
	ts, rest, _ := strings.Cut(rest, " ")
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return l, false
	}
	l.Time = t
	if lv, ok := strings.CutPrefix(rest, "level="); ok {
		lv, _, _ = strings.Cut(lv, " ")
		_ = l.Level.UnmarshalText([]byte(lv))
	}
	return l, true
}

// ParseLevel reads a level as people write it: debug, info, warn, error
// (or verbose, normal); ok is false for none of them.
func ParseLevel(s string) (slog.Level, bool) {
	switch strings.ToLower(s) {
	case "debug", "verbose", "all":
		return slog.LevelDebug, true
	case "info", "normal":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error", "errors":
		return slog.LevelError, true
	}
	return 0, false
}

// Read is the log in home from since on, records at min or above, oldest
// first. Lines that are no record (a crash's trace) come with the record
// before them, whatever its level.
func Read(home string, since time.Time, min slog.Level) []Line {
	Flush() // what this process has not written yet
	var out []Line
	for _, f := range files(Dir(home)) {
		if f.mod.Before(since) {
			continue
		}
		fh, err := os.Open(f.path)
		if err != nil {
			continue
		}
		out = scan(fh, since, min, out)
		fh.Close()
	}
	return out
}

func scan(r io.Reader, since time.Time, min slog.Level, out []Line) []Line {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	keep := false
	for sc.Scan() {
		l, ok := parse(sc.Text())
		if ok {
			keep = !l.Time.Before(since) && l.Level >= min
		}
		if keep {
			out = append(out, l)
		}
	}
	return out
}

// Follow calls fn with each record at min or above written to the log in
// home from now until ctx ends.
func Follow(ctx context.Context, home string, min slog.Level, fn func(Line)) {
	var path string
	var off int64
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for first := true; ; first = false {
		fs := files(Dir(home))
		if len(fs) > 0 {
			last := fs[len(fs)-1]
			if last.path != path {
				path, off = last.path, 0
				if first {
					off = last.size
				}
			}
			if f, err := os.Open(path); err == nil {
				if fi, err := f.Stat(); err == nil && fi.Size() < off {
					off = 0 // a new part under the same name
				}
				if _, err := f.Seek(off, io.SeekStart); err == nil {
					b, _ := io.ReadAll(f)
					if i := strings.LastIndexByte(string(b), '\n'); i >= 0 {
						for _, l := range scan(strings.NewReader(string(b[:i+1])), time.Time{}, min, nil) {
							fn(l)
						}
						off += int64(i + 1)
					}
				}
				f.Close()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
