// Package applog is Paddock's log on disk, for finding a bug someone
// reports: what the gateway, agentd, the Hub's device link, the team
// layer, the rules engine and the app shell did, and what went wrong.
// `paddock logs` reads it, `paddock diagnose` and Settings › Diagnostics
// copy a bounded part of it (Bundle).
//
// One file a day, logs/paddock-YYYY-MM-DD.log in Paddock's home; a day
// that passes PartSize goes on in a new file. Files older than KeepDays
// are deleted, and the oldest while all of them pass MaxTotal. A process
// has one writer (Start): the services the app hosts share it.
//
// The setting is this machine's (logging.json in the home, Setting): on
// at "normal" by default (Info and above); "verbose" adds the Debug
// records (each request's route, each agent process's start and end, ACP
// method names and timings, rule firings) and goes back to normal by
// itself after VerboseFor; off writes nothing. A change applies at once in
// this process and within seconds in the others.
//
// The log writes little: records wait in memory and go to the file every
// FlushEvery (an error at once, and on Flush), with no fsync;
// a record repeated within RepeatWindow is written once and then counted
// ("repeated 41 times in 10m0s"); and a rate cap (a token bucket, higher
// when verbose) drops what passes it and says how much it dropped, so a
// bug cannot fill the disk. A crash loses at most the last FlushEvery of
// Info and Debug records.
//
// Never logged: prompts, replies, file contents and diffs. No service
// logs them, the handler drops any attribute named like them (prompt,
// text, content, reply, diff, patch), and every line is redacted before
// it is written (Redact): keys and tokens, headers, proxy passwords,
// pairing secrets, relay tokens, emails shortened, the home folder as ~.
package applog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
)

// The bounds of the log on disk.
const (
	KeepDays = 7
	MaxTotal = 20 << 20
	PartSize = 5 << 20
	// LineMost bounds one record; the rest is cut.
	LineMost = 4 << 10
	// VerboseFor is how long "verbose" lasts before it is normal again.
	VerboseFor = 24 * time.Hour
	// FlushEvery is how long a record waits in memory at most.
	FlushEvery = 3 * time.Second
	// RepeatWindow is how long a repeated record is counted, not written.
	RepeatWindow = 10 * time.Minute
)

// The rate cap: records per second sustained, and the burst above it.
var (
	rateNormal, burstNormal   = 2.0, 500.0
	rateVerbose, burstVerbose = 20.0, 2000.0
)

// The levels of the setting.
const (
	LevelNormal  = "normal"
	LevelVerbose = "verbose"
)

// Setting is whether this machine keeps the log, and how much of it.
type Setting struct {
	Off   bool   `json:"off,omitempty"`
	Level string `json:"level,omitempty"` // LevelNormal ("") or LevelVerbose
	// Until is when "verbose" turns back to normal (SaveSetting sets it).
	Until time.Time `json:"until,omitzero"`
}

// Normal is s with its level spelled out.
func (s Setting) Normal() Setting {
	if s.Level != LevelVerbose {
		s.Level = LevelNormal
		s.Until = time.Time{}
	}
	return s
}

// expired is s as it is at now: verbose past its time is normal.
func (s Setting) expired(now time.Time) Setting {
	if s.Level == LevelVerbose && !s.Until.IsZero() && !now.Before(s.Until) {
		s.Level, s.Until = LevelNormal, time.Time{}
	}
	return s
}

// min is the lowest level written under s.
func (s Setting) min() slog.Level {
	switch {
	case s.Off:
		return levelOff
	case s.Level == LevelVerbose:
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

const levelOff = slog.Level(127)

// Dir is the log's folder in home.
func Dir(home string) string { return filepath.Join(home, "logs") }

// SettingFile is the setting's file in home.
func SettingFile(home string) string { return filepath.Join(home, "logging.json") }

// LoadSetting is the setting kept in home; no file is the default.
// Verbose past its Until is normal (one saved before Until was kept ends
// VerboseFor after it was saved).
func LoadSetting(home string) Setting {
	var s Setting
	if b, err := os.ReadFile(SettingFile(home)); err == nil {
		_ = json.Unmarshal(b, &s)
		if s.Level == LevelVerbose && s.Until.IsZero() {
			if fi, err := os.Stat(SettingFile(home)); err == nil {
				s.Until = fi.ModTime().Add(VerboseFor)
			}
		}
	}
	return s.Normal().expired(time.Now())
}

// SaveSetting keeps s in home; this process follows it at once. Verbose
// lasts VerboseFor from now.
func SaveSetting(home string, s Setting) error {
	s = s.Normal()
	if s.Level == LevelVerbose {
		s.Until = time.Now().Add(VerboseFor).Truncate(time.Second)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(s)
	tmp := SettingFile(home) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, SettingFile(home)); err != nil {
		return err
	}
	std.mu.Lock()
	if std.home == home {
		std.apply(s)
	}
	std.mu.Unlock()
	if s.Off {
		return nil
	}
	slog.New(Handler()).Info("logging", "level", s.Level)
	return nil
}

// ---- this process's log ----

var std state

type state struct {
	mu      sync.Mutex
	home    string
	w       *file
	set     Setting
	level   slog.LevelVar
	checked time.Time
	mod     time.Time
}

func init() { std.level.Set(levelOff) }

// Start makes this process write its log in home, under the setting kept
// there. Again with another home, it moves there.
func Start(home string) {
	std.mu.Lock()
	defer std.mu.Unlock()
	if std.home == home && std.w != nil {
		return
	}
	if std.w != nil {
		std.w.close()
	}
	std.home, std.w, std.checked, std.mod = home, &file{dir: Dir(home)}, time.Time{}, time.Time{}
	lim.reset()
	std.refreshLocked()
}

// Stop closes the log; nothing is written after it (tests).
func Stop() {
	std.mu.Lock()
	defer std.mu.Unlock()
	if std.w != nil {
		std.w.close()
	}
	std.home, std.w = "", nil
	std.level.Set(levelOff)
}

// Home is the home this process logs in, "" before Start.
func Home() string {
	std.mu.Lock()
	defer std.mu.Unlock()
	return std.home
}

// Current is the setting this process follows.
func Current() Setting {
	std.mu.Lock()
	defer std.mu.Unlock()
	std.refreshLocked()
	return std.set
}

// apply follows s (mu held).
func (st *state) apply(s Setting) {
	st.set = s
	st.level.Set(s.min())
	if st.w != nil && s.Off {
		st.w.close() // nothing more until it is on again
	}
}

// refreshLocked reads the setting again when its file changed, at most
// every two seconds (mu held).
func (st *state) refreshLocked() {
	if st.home == "" || time.Since(st.checked) < 2*time.Second {
		return
	}
	st.checked = time.Now()
	if e := st.set.expired(st.checked); e != st.set {
		st.apply(e) // verbose ran its time
	}
	var mod time.Time
	if fi, err := os.Stat(SettingFile(st.home)); err == nil {
		mod = fi.ModTime()
	}
	if !st.mod.IsZero() && mod.Equal(st.mod) {
		return
	}
	st.mod = mod
	if mod.IsZero() {
		st.mod = time.Unix(1, 0) // no file: the default, read once
	}
	st.apply(LoadSetting(st.home))
}

// Flush writes the records waiting in memory now (before a process ends,
// and before this process reads its own log).
func Flush() {
	std.mu.Lock()
	w := std.w
	std.mu.Unlock()
	if w != nil {
		w.flush()
	}
}

var errClosed = errors.New("applog: not started")

// write writes one record, redacted, to the file (std.mu not held).
func write(p []byte) error {
	std.mu.Lock()
	w := std.w
	std.mu.Unlock()
	if w == nil {
		return errClosed
	}
	return w.write(p, time.Now())
}

// ---- the files ----

// file is the log's folder and the day's file open in it. Records wait in
// buf until the timer (FlushEvery after the first of them), a full
// buffer, a new file, Flush or close writes them, in one write.
type file struct {
	mu    sync.Mutex
	dir   string
	day   string
	f     *os.File
	size  int64 // the file's, with what waits in buf
	buf   []byte
	timer *time.Timer
}

const (
	prefix  = "paddock-"
	bufMost = 64 << 10 // a buffer this full is written at once
)

func (w *file) write(p []byte, now time.Time) error {
	if len(p) > LineMost {
		p = append(append([]byte{}, p[:LineMost]...), []byte(" …(cut)\n")...)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	day := now.Format(time.DateOnly)
	full := w.f != nil && w.day == day && w.size > 0 && w.size+int64(len(p)) > PartSize
	if w.f == nil || w.day != day || full {
		if err := w.open(day, now, int64(len(p))); err != nil {
			return err
		}
	}
	w.buf = append(w.buf, p...)
	w.size += int64(len(p))
	if len(w.buf) >= bufMost {
		return w.flushLocked()
	}
	if w.timer == nil {
		w.timer = time.AfterFunc(FlushEvery, w.flush)
	}
	return nil
}

// flush writes what waits (the timer's).
func (w *file) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.flushLocked()
}

func (w *file) flushLocked() error {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	if len(w.buf) == 0 || w.f == nil {
		w.buf = w.buf[:0]
		return nil
	}
	_, err := w.f.Write(w.buf)
	if cap(w.buf) > bufMost {
		w.buf = nil // a burst's buffer is not kept
	} else {
		w.buf = w.buf[:0]
	}
	return err
}

// open opens day's file to append to; when it has no room for need more
// bytes, it is kept under the time and a new one begins.
func (w *file) open(day string, now time.Time, need int64) error {
	if w.f != nil {
		_ = w.flushLocked()
		w.f.Close()
		w.f = nil
	}
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(w.dir, prefix+day+".log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 0 && fi.Size()+need > PartSize {
		_ = os.Rename(path, filepath.Join(w.dir, prefix+day+"-"+now.Format("150405")+".log"))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	w.f, w.day, w.size = f, day, 0
	if fi, err := f.Stat(); err == nil {
		w.size = fi.Size()
	}
	_ = debug.SetCrashOutput(f, debug.CrashOptions{}) // a crash's trace goes here too
	prune(w.dir, now, path)                           // a new file: the start, a new day or a new part
	return nil
}

func (w *file) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f != nil {
		_ = w.flushLocked()
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		w.f.Close()
		w.f = nil
	}
}

// logFile is one of the log's files.
type logFile struct {
	path string
	mod  time.Time
	size int64
}

// files are the log's files in dir, oldest first.
func files(dir string) []logFile {
	ents, _ := os.ReadDir(dir)
	var out []logFile
	for _, e := range ents {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			out = append(out, logFile{filepath.Join(dir, e.Name()), fi.ModTime(), fi.Size()})
		}
	}
	slices.SortFunc(out, func(a, b logFile) int { return a.mod.Compare(b.mod) })
	return out
}

// prune deletes the files older than KeepDays, then the oldest while all
// of them pass MaxTotal; keep is the file being written.
func prune(dir string, now time.Time, keep string) {
	fs := files(dir)
	var total int64
	for _, f := range fs {
		total += f.size
	}
	for _, f := range fs {
		if f.path == keep {
			continue
		}
		if now.Sub(f.mod) > KeepDays*24*time.Hour || total > MaxTotal {
			if os.Remove(f.path) == nil {
				total -= f.size
			}
		}
	}
}

// Size is how much the log in home takes on disk, and in how many files.
func Size(home string) (bytes int64, n int) {
	Flush()
	for _, f := range files(Dir(home)) {
		bytes += f.size
		n++
	}
	return bytes, n
}

// ---- the handler ----

// Handler writes records to this process's log, redacted, under the
// setting (nothing before Start). A handler made before Start writes
// once it is called.
func Handler() slog.Handler {
	return &handler{h: slog.NewTextHandler(writer{}, &slog.HandlerOptions{Level: &std.level, ReplaceAttr: drop})}
}

// Tee is a handler that writes both to h (stderr, as before) and to the log.
func Tee(h slog.Handler) slog.Handler { return tee{h, Handler()} }

type handler struct{ h slog.Handler }

func (h *handler) Enabled(ctx context.Context, l slog.Level) bool {
	std.mu.Lock()
	std.refreshLocked()
	std.mu.Unlock()
	return h.h.Enabled(ctx, l)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelInfo && lim.repeated(r) {
		return nil // counted; said when its window ends
	}
	if !lim.take(r.Time) {
		return nil
	}
	err := h.h.Handle(ctx, r)
	if r.Level >= slog.LevelError {
		Flush() // an error is on disk at once
	}
	return err
}
func (h *handler) WithAttrs(as []slog.Attr) slog.Handler {
	return &handler{h.h.WithAttrs(as)}
}
func (h *handler) WithGroup(name string) slog.Handler { return &handler{h.h.WithGroup(name)} }

// writer is the log's file seen from the text handler: one record per
// Write, redacted.
type writer struct{}

func (writer) Write(p []byte) (int, error) {
	if err := write([]byte(Redact(string(p)))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// contentKeys name what a person wrote or a program produced: never
// logged, whatever logs it.
var contentKeys = map[string]bool{"prompt": true, "text": true, "content": true, "reply": true, "diff": true, "patch": true}

func drop(groups []string, a slog.Attr) slog.Attr {
	if contentKeys[strings.ToLower(a.Key)] {
		return slog.String(a.Key, "[omitted]")
	}
	return a
}

// tee sends a record to two handlers.
type tee struct{ a, b slog.Handler }

func (t tee) Enabled(ctx context.Context, l slog.Level) bool {
	return t.a.Enabled(ctx, l) || t.b.Enabled(ctx, l)
}

func (t tee) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	if t.a.Enabled(ctx, r.Level) {
		errs = append(errs, t.a.Handle(ctx, r.Clone()))
	}
	if t.b.Enabled(ctx, r.Level) {
		errs = append(errs, t.b.Handle(ctx, r))
	}
	return errors.Join(errs...)
}

func (t tee) WithAttrs(as []slog.Attr) slog.Handler {
	return tee{t.a.WithAttrs(as), t.b.WithAttrs(as)}
}

func (t tee) WithGroup(name string) slog.Handler {
	return tee{t.a.WithGroup(name), t.b.WithGroup(name)}
}

// String is the setting in a few words (the bundle's).
func (s Setting) String() string {
	if s.Off {
		return "off"
	}
	return fmt.Sprintf("on, %s", s.Normal().Level)
}
