package browser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The browser's lifetime. Paddock starts its Chrome on demand (an agent's
// browser tool call, Open in the Browser page) in a process group of its
// own, so that it outlives the agent that asked for it. The Hub stops it
// again (Keeper):
//
//   - when nobody has used it for IdleStop (default 10 minutes): an
//     agent's tool call, Open, a tab brought to the front, the live
//     viewer's pictures and input. Reading the Browser page's status and
//     its small tab pictures, which the app asks every 3 seconds while
//     the page shows, is not use: a page left open does not keep Chrome
//     running;
//   - when the Hub exits.
//
// The next use starts it again on the same profile, so sign-ins stay.
// Use is recorded in <home>/browser/used (its time), so that the separate
// `paddock mcp-browser` processes of the agents and the app's own
// Browser page count too. Only the Chrome running on Paddock's profile is
// ever stopped: its pid (the profile's SingletonLock, else the pid
// Paddock wrote when it started it) and that process's command line,
// which must name the profile in --user-data-dir. A Chrome found running
// on the profile when the Hub starts (left over from an earlier run) is
// adopted: it gets a whole idle period from the Hub's start, then stops
// like one the Hub started.

// DefaultIdleStop is how long the browser runs unused before the Hub
// stops it.
const DefaultIdleStop = 10 * time.Minute

// IdleStop is how long the browser may run unused: IdleMinutes, else
// DefaultIdleStop; 0 when it is never stopped for being idle.
func (s Settings) IdleStop() time.Duration {
	switch {
	case s.IdleMinutes < 0:
		return 0
	case s.IdleMinutes > 0:
		return time.Duration(s.IdleMinutes) * time.Minute
	}
	return DefaultIdleStop
}

func (b *Browser) usedPath() string { return filepath.Join(b.Dir(), "used") }

func (b *Browser) pidPath() string { return filepath.Join(b.Dir(), "chrome.pid") }

// markEvery is the least time between two writes of the use record.
const markEvery = 30 * time.Second

var marks struct {
	sync.Mutex
	at map[string]time.Time // use record -> when this process last wrote it
}

// MarkUsed records that the browser is used now. Cheap enough for every
// tool call and viewer picture: the record is written at most every
// markEvery.
func (b *Browser) MarkUsed() {
	p := b.usedPath()
	now := time.Now()
	marks.Lock()
	if now.Sub(marks.at[p]) < markEvery && now.After(marks.at[p]) {
		marks.Unlock()
		return
	}
	if marks.at == nil {
		marks.at = map[string]time.Time{}
	}
	marks.at[p] = now
	marks.Unlock()
	if err := os.Chtimes(p, now, now); errors.Is(err, fs.ErrNotExist) {
		if os.MkdirAll(b.Dir(), 0o700) == nil && os.WriteFile(p, nil, 0o600) == nil {
			_ = os.Chtimes(p, now, now)
		}
	}
}

// LastUsed is when the browser was last used (zero when never).
func (b *Browser) LastUsed() time.Time {
	st, err := os.Stat(b.usedPath())
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

// writePID records the pid of the browser Paddock started.
func (b *Browser) writePID(pid int) {
	_ = os.WriteFile(b.pidPath(), []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

// forgetPID removes the pid record when it is pid's.
func (b *Browser) forgetPID(pid int) {
	if readPID(b.pidPath()) == pid {
		_ = os.Remove(b.pidPath())
	}
}

func readPID(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// lockPID is the pid in the profile's SingletonLock ("<host>-<pid>",
// macOS and Linux), when it is this machine's; 0 else.
func lockPID(profile string) int {
	t, err := os.Readlink(filepath.Join(profile, "SingletonLock"))
	if err != nil {
		return 0
	}
	i := strings.LastIndexByte(t, '-')
	if i < 0 {
		return 0
	}
	if host, _ := os.Hostname(); t[:i] != host {
		return 0
	}
	pid, err := strconv.Atoi(t[i+1:])
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

// hasProfileArg reports whether a command line names profile as its
// --user-data-dir (the whole path: not a longer one that starts with it).
func hasProfileArg(cmdline, profile string) bool {
	if profile == "" {
		return false
	}
	flag := "--user-data-dir=" + profile
	for rest := cmdline; ; {
		i := strings.Index(rest, flag)
		if i < 0 {
			return false
		}
		rest = rest[i+len(flag):]
		if rest == "" || rest[0] == ' ' || rest[0] == '"' || rest[0] == '\x00' {
			return true
		}
	}
}

// commandLine reads a process's command line; a variable for tests.
var commandLine = processCommandLine

// OwnPID is the pid of the Chrome running on Paddock's profile, checked
// against its command line; 0 when none runs.
func (b *Browser) OwnPID() int {
	profile := b.Profile()
	if !profileInUse(profile) {
		return 0
	}
	for _, pid := range []int{lockPID(profile), readPID(b.pidPath())} {
		if pid <= 0 || pid == os.Getpid() || !processRuns(pid) {
			continue
		}
		if cl, err := commandLine(pid); err == nil && hasProfileArg(cl, profile) {
			return pid
		}
	}
	return 0
}

// Stop timings: how long the browser gets after Browser.close, and after
// the terminate signal, before the next step.
var (
	closeGrace = 2 * time.Second
	termGrace  = 2 * time.Second
)

// StopOwn stops the Chrome running on Paddock's profile, if one does:
// Browser.close over its DevTools socket, then a terminate signal to it
// (and its process group), then a kill. It never touches a process whose
// command line does not name Paddock's profile. It reports whether one
// was stopped.
func (b *Browser) StopOwn(ctx context.Context) (bool, error) {
	pid := b.OwnPID()
	if pid == 0 {
		return false, nil
	}
	gone := func(d time.Duration) bool {
		end := time.Now().Add(d)
		for {
			if !b.stillRuns(pid) {
				return true
			}
			if time.Now().After(end) || ctx.Err() != nil {
				return false
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	defer b.forgetPID(pid)
	if b.closeOverCDP(ctx) == nil && gone(closeGrace) {
		return true, nil
	}
	// Check once more before signalling: the pid must still be the
	// browser on our profile.
	if cl, err := commandLine(pid); err != nil || !hasProfileArg(cl, b.Profile()) {
		return !b.stillRuns(pid), nil
	}
	_ = terminate(pid)
	if gone(termGrace) {
		return true, nil
	}
	if err := forceKill(pid); err != nil {
		return false, fmt.Errorf("stop the browser (pid %d): %w", pid, err)
	}
	gone(time.Second)
	return true, nil
}

// stillRuns: pid runs, and where pids cannot be asked (Windows), the
// profile is still held.
func (b *Browser) stillRuns(pid int) bool {
	if runtime.GOOS == "windows" {
		return profileInUse(b.Profile())
	}
	return processRuns(pid)
}

// closeOverCDP sends Browser.close to the browser on Paddock's profile:
// the browser socket its DevToolsActivePort names (that path carries
// the browser's own id, so another browser on the port refuses it).
func (b *Browser) closeOverCDP(ctx context.Context) error {
	data, err := os.ReadFile(filepath.Join(b.Profile(), "DevToolsActivePort"))
	if err != nil {
		return err
	}
	lines := strings.Fields(string(data))
	if len(lines) < 2 {
		return errors.New("DevToolsActivePort: no browser socket")
	}
	port, err := strconv.Atoi(lines[0])
	if err != nil || port <= 0 || !strings.HasPrefix(lines[1], "/devtools/browser/") {
		return errors.New("DevToolsActivePort: unreadable")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, fmt.Sprintf("ws://127.0.0.1:%d%s", port, lines[1]), nil)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	return conn.Write(ctx, websocket.MessageText, []byte(`{"id":1,"method":"Browser.close"}`))
}

// Keeper stops the browser when it has not been used for a while and
// when the Hub exits. One per Hub.
type Keeper struct {
	browser func() *Browser // settings read again at each check
	log     *slog.Logger
	start   time.Time
	// pidOf and stop: the browser's, unless a test changes them.
	pidOf func(*Browser) int
	stop  func(*Browser, context.Context) (bool, error)

	mu     sync.Mutex
	timer  *time.Timer
	closed bool
}

// StartKeeper watches the browser of home. It does no work at start: the
// first check comes one idle period later.
func StartKeeper(home string, log *slog.Logger) *Keeper {
	return newKeeper(func() *Browser { return New(home) }, log)
}

func newKeeper(b func() *Browser, log *slog.Logger) *Keeper {
	if log == nil {
		log = slog.Default()
	}
	k := &Keeper{browser: b, log: log, start: time.Now(),
		pidOf: (*Browser).OwnPID, stop: (*Browser).StopOwn}
	k.mu.Lock()
	k.timer = time.AfterFunc(k.period(b()), k.check)
	k.mu.Unlock()
	return k
}

// period is the idle period of b, DefaultIdleStop when it never stops
// (its settings are read again then).
func (k *Keeper) period(b *Browser) time.Duration {
	if d := b.Settings.IdleStop(); d > 0 {
		return d
	}
	return DefaultIdleStop
}

// check stops the browser when it has run unused for its idle period,
// and schedules the next check: when that period would end, or a whole
// period from now when the browser is not running. A browser started in
// between (by an agent's `paddock mcp-browser`) has a fresh use record,
// so it is never stopped early.
func (k *Keeper) check() {
	b := k.browser()
	idle := b.Settings.IdleStop()
	next := k.period(b)
	if idle > 0 {
		if pid := k.pidOf(b); pid != 0 {
			last := b.LastUsed()
			if last.Before(k.start) {
				last = k.start // adopted: a whole period from the Hub's start
			}
			if unused := time.Since(last); unused >= idle {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				stopped, err := k.stop(b, ctx)
				cancel()
				switch {
				case err != nil:
					k.log.Warn("browser: idle stop", "pid", pid, "err", err)
				case stopped:
					k.log.Info("browser: stopped after idle", "pid", pid, "unused", unused.Round(time.Second))
				}
			} else {
				next = idle - unused
			}
		}
	}
	k.mu.Lock()
	if !k.closed {
		k.timer.Reset(next)
	}
	k.mu.Unlock()
}

// Close ends the watch and stops the browser (the Hub exits).
func (k *Keeper) Close() {
	k.mu.Lock()
	if k.closed {
		k.mu.Unlock()
		return
	}
	k.closed = true
	k.timer.Stop()
	k.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b := k.browser()
	if pid := k.pidOf(b); pid != 0 {
		if stopped, err := k.stop(b, ctx); err != nil {
			k.log.Warn("browser: stop at exit", "pid", pid, "err", err)
		} else if stopped {
			k.log.Info("browser: stopped at exit", "pid", pid)
		}
	}
}
