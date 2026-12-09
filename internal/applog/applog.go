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
// method names and timings, rule firings); off writes nothing. A change
// applies at once in this process and within seconds in the others.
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
}

// Normal is s with its level spelled out.
func (s Setting) Normal() Setting {
	if s.Level != LevelVerbose {
		s.Level = LevelNormal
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
func LoadSetting(home string) Setting {
	var s Setting
	if b, err := os.ReadFile(SettingFile(home)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s.Normal()
}

// SaveSetting keeps s in home; this process follows it at once.
func SaveSetting(home string, s Setting) error {
	s = s.Normal()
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

// file is the log's folder and the day's file open in it.
type file struct {
	mu     sync.Mutex
	dir    string
	day    string
	f      *os.File
	size   int64
	pruned time.Time
}

const prefix = "paddock-"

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
	n, err := w.f.Write(p)
	w.size += int64(n)
	return err
}

// open opens day's file to append to; when it has no room for need more
// bytes, it is kept under the time and a new one begins.
func (w *file) open(day string, now time.Time, need int64) error {
	if w.f != nil {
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
	if now.Sub(w.pruned) > time.Hour || w.pruned.IsZero() {
		w.pruned = now
		prune(w.dir, now, path)
	}
	return nil
}

func (w *file) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f != nil {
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

func (h *handler) Handle(ctx context.Context, r slog.Record) error { return h.h.Handle(ctx, r) }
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
