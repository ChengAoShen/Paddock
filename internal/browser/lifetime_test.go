package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

// fakeKeeper is a Keeper on b whose browser "runs" while pid is set and
// whose stop is counted.
type fakeKeeper struct {
	mu    sync.Mutex
	pid   int
	stops int
}

func (f *fakeKeeper) running(pid int) { f.mu.Lock(); f.pid = pid; f.mu.Unlock() }

func (f *fakeKeeper) stopped() int { f.mu.Lock(); defer f.mu.Unlock(); return f.stops }

func startFakeKeeper(b *Browser) (*Keeper, *fakeKeeper) {
	f := &fakeKeeper{}
	k := &Keeper{browser: func() *Browser { return b }, log: nil, start: time.Now(),
		pidOf: func(*Browser) int { f.mu.Lock(); defer f.mu.Unlock(); return f.pid },
		stop: func(*Browser, context.Context) (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.pid == 0 {
				return false, nil
			}
			f.pid = 0
			f.stops++
			return true, nil
		}}
	k = newKeeperWith(k)
	return k, f
}

// newKeeperWith arms k as newKeeper does.
func newKeeperWith(k *Keeper) *Keeper {
	if k.log == nil {
		k.log = discardLog()
	}
	k.mu.Lock()
	k.timer = time.AfterFunc(k.period(k.browser()), k.check)
	k.mu.Unlock()
	return k
}

// The browser stops after the idle period with no use; a use puts the
// stop back by a whole period; the next use after the stop starts it
// again (here: it runs again), and it stops again after its own period.
func TestKeeperStopsIdleBrowser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(t.TempDir())
		k, f := startFakeKeeper(b)
		defer k.Close()
		f.running(42)
		b.MarkUsed() // t=0
		time.Sleep(9 * time.Minute)
		synctest.Wait()
		if f.stopped() != 0 {
			t.Fatal("stopped before the idle period")
		}
		b.MarkUsed() // t=9m: the stop moves to t=19m
		time.Sleep(9*time.Minute + 59*time.Second)
		synctest.Wait()
		if f.stopped() != 0 {
			t.Fatal("stopped although used 9m59s ago")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if f.stopped() != 1 {
			t.Fatalf("stops %d after 10 minutes unused, want 1", f.stopped())
		}
		// Used again at t=25m (an agent's call starts it again).
		time.Sleep(6 * time.Minute)
		f.running(43)
		b.MarkUsed()
		time.Sleep(9 * time.Minute)
		synctest.Wait()
		if f.stopped() != 1 {
			t.Fatal("the relaunched browser stopped early")
		}
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		if f.stopped() != 2 {
			t.Fatalf("stops %d, want 2", f.stopped())
		}
	})
}

// A browser left running by an earlier Hub (no use since) is adopted: a
// whole period from the Hub's start, then stopped.
func TestKeeperAdoptsLeftover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(t.TempDir())
		k, f := startFakeKeeper(b)
		defer k.Close()
		f.running(7)
		time.Sleep(10*time.Minute - time.Second)
		synctest.Wait()
		if f.stopped() != 0 {
			t.Fatal("stopped before a whole period")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if f.stopped() != 1 {
			t.Fatal("the leftover browser was not stopped")
		}
	})
}

// Idle minutes below zero: never stopped for being idle; the Hub's exit
// still stops it, and no check runs after.
func TestKeeperNeverAndClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(t.TempDir())
		b.Settings.IdleMinutes = -1
		k, f := startFakeKeeper(b)
		f.running(9)
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if f.stopped() != 0 {
			t.Fatal("stopped although idle stop is off")
		}
		k.Close()
		if f.stopped() != 1 {
			t.Fatal("the Hub's exit did not stop the browser")
		}
		f.running(10)
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if f.stopped() != 1 {
			t.Fatal("a check ran after Close")
		}
	})
}

func TestIdleStopSetting(t *testing.T) {
	for _, c := range []struct {
		min  int
		want time.Duration
	}{{0, DefaultIdleStop}, {3, 3 * time.Minute}, {-1, 0}} {
		if got := (Settings{IdleMinutes: c.min}).IdleStop(); got != c.want {
			t.Errorf("IdleMinutes %d: %v, want %v", c.min, got, c.want)
		}
	}
}

func TestHasProfileArg(t *testing.T) {
	p := "/Users/x/.paddock/browser/profile"
	for _, c := range []struct {
		cl   string
		want bool
	}{
		{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome --user-data-dir=" + p + " --remote-debugging-port=9333", true},
		{"chrome --remote-debugging-port=9333 --user-data-dir=" + p, true},
		{`"C:\chrome.exe" "--user-data-dir=` + p + `" --x`, true},
		{"chrome --user-data-dir=" + p + "2 --x", false}, // another folder
		{"chrome --user-data-dir=/Users/x/Library/Application Support/Google/Chrome", false},
		{"chrome", false},
	} {
		if got := hasProfileArg(c.cl, p); got != c.want {
			t.Errorf("%q: %v, want %v", c.cl, got, c.want)
		}
	}
	if hasProfileArg("chrome --user-data-dir=", "") {
		t.Error("an empty profile matched")
	}
}

// fakeChromeMain is the test binary standing in for Chrome: it records
// its command line, holds the profile (SingletonLock, DevToolsActivePort)
// and answers /json/version and Browser.close on its debugging port.
// mode "deaf" ignores Browser.close and SIGTERM.
func fakeChromeMain(mode string) {
	var profile string
	port := 0
	for _, a := range os.Args[1:] {
		if v, ok := strings.CutPrefix(a, "--user-data-dir="); ok {
			profile = v
		}
		if v, ok := strings.CutPrefix(a, "--remote-debugging-port="); ok {
			port, _ = strconv.Atoi(v)
		}
	}
	if mode == "deaf" {
		signal.Ignore(syscall.SIGTERM)
	}
	if profile == "" {
		select {} // a process that is not Paddock's browser
	}
	_ = os.MkdirAll(profile, 0o700)
	f, _ := os.OpenFile(filepath.Join(profile, "..", "launches"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
	f.Close()
	host, _ := os.Hostname()
	lock := filepath.Join(profile, "SingletonLock")
	_ = os.Remove(lock)
	_ = os.Symlink(fmt.Sprintf("%s-%d", host, os.Getpid()), lock)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		os.Exit(3)
	}
	path := fmt.Sprintf("/devtools/browser/fake-%d", os.Getpid())
	active := filepath.Join(profile, "DevToolsActivePort")
	_ = os.WriteFile(active, []byte(fmt.Sprintf("%d\n%s", ln.Addr().(*net.TCPAddr).Port, path)), 0o600)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /json/version", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Version{Browser: "Fake/1", WebSocket: "ws://" + r.Host + path})
	})
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_, data, err := c.Read(r.Context())
		if err == nil && strings.Contains(string(data), "Browser.close") && mode != "deaf" {
			_ = os.Remove(lock)
			_ = os.Remove(active)
			os.Exit(0)
		}
		_ = c.CloseNow()
	})
	_ = http.Serve(ln, mux)
}

func needUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("process groups and SingletonLock: unix only")
	}
}

// fakeBrowser is a Browser whose "Chrome" is the test binary.
func fakeBrowser(t *testing.T, mode string) *Browser {
	t.Helper()
	t.Setenv("BROWSER_FAKE_CHROME", mode)
	b := New(t.TempDir())
	b.Settings.Port = freePort(t)
	exe, _ := os.Executable()
	b.Find = func() (Install, error) { return Install{Name: "Fake Chrome", Path: exe}, nil }
	return b
}

// Ensure starts the browser on Paddock's profile and records its pid;
// StopOwn closes it over CDP; the next Ensure starts it again on the same
// profile.
func TestStopOwnAndRelaunch(t *testing.T) {
	needUnix(t)
	b := fakeBrowser(t, "1")
	ctx := context.Background()
	if err := b.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	pid := b.OwnPID()
	if pid == 0 || readPID(b.pidPath()) != pid {
		t.Fatalf("OwnPID %d, pid file %d", pid, readPID(b.pidPath()))
	}
	if b.LastUsed().IsZero() {
		t.Error("Ensure did not record a use")
	}
	stopped, err := b.StopOwn(ctx)
	if err != nil || !stopped {
		t.Fatalf("StopOwn: %v %v", stopped, err)
	}
	if processRuns(pid) || b.Running(ctx) != nil || b.OwnPID() != 0 {
		t.Fatal("still running after StopOwn")
	}
	if _, err := os.Stat(b.pidPath()); !os.IsNotExist(err) {
		t.Error("pid file left")
	}
	if err := b.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	defer b.StopOwn(ctx)
	data, _ := os.ReadFile(filepath.Join(b.Dir(), "launches"))
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("launches %q", lines)
	}
	for _, l := range lines {
		if !hasProfileArg(l, b.Profile()) {
			t.Errorf("launched without Paddock's profile: %q", l)
		}
	}
}

// A browser that ignores Browser.close and SIGTERM is killed.
func TestStopOwnKillsDeafBrowser(t *testing.T) {
	needUnix(t)
	defer func(c, tg time.Duration) { closeGrace, termGrace = c, tg }(closeGrace, termGrace)
	closeGrace, termGrace = 300*time.Millisecond, 300*time.Millisecond
	b := fakeBrowser(t, "deaf")
	ctx := context.Background()
	if err := b.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	pid := b.OwnPID()
	if pid == 0 {
		t.Fatal("no pid")
	}
	if stopped, err := b.StopOwn(ctx); err != nil || !stopped {
		t.Fatalf("StopOwn: %v %v", stopped, err)
	}
	time.Sleep(200 * time.Millisecond)
	if processRuns(pid) {
		_ = forceKill(pid)
		t.Fatal("the deaf browser still runs")
	}
}

// A process whose command line does not name Paddock's profile is never
// touched, even when the profile's lock and the pid file point at it (a
// reused pid, or the person's own Chrome).
func TestStopOwnLeavesOtherChrome(t *testing.T) {
	needUnix(t)
	b := fakeBrowser(t, "1")
	other := filepath.Join(t.TempDir(), "Chrome")
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "--user-data-dir="+other)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	time.Sleep(300 * time.Millisecond) // it writes its own profile's files
	_ = os.MkdirAll(b.Profile(), 0o700)
	host, _ := os.Hostname()
	if err := os.Symlink(fmt.Sprintf("%s-%d", host, pid), filepath.Join(b.Profile(), "SingletonLock")); err != nil {
		t.Fatal(err)
	}
	b.writePID(pid)
	if got := b.OwnPID(); got != 0 {
		t.Fatalf("OwnPID %d: took another profile's process", got)
	}
	if stopped, err := b.StopOwn(context.Background()); stopped || err != nil {
		t.Fatalf("StopOwn: %v %v", stopped, err)
	}
	k := newKeeper(func() *Browser { return b }, discardLog())
	k.Close() // the Hub exits
	time.Sleep(200 * time.Millisecond)
	if !processRuns(pid) {
		t.Fatal("another profile's process was stopped")
	}
}

// The Hub's exit stops the browser it (or an agent) started.
func TestKeeperCloseStopsRealProcess(t *testing.T) {
	needUnix(t)
	b := fakeBrowser(t, "1")
	if err := b.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	pid := b.OwnPID()
	k := newKeeper(func() *Browser { return b }, discardLog())
	k.Close()
	if processRuns(pid) {
		_ = forceKill(pid)
		t.Fatal("the browser outlived the Hub")
	}
}

func discardLog() *slog.Logger { return slog.New(slog.DiscardHandler) }
