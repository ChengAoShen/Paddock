// Package browser is Paddock's own long-running browser that agents
// drive: an installed Chrome, Edge, Chromium or Brave started headed with
// a profile of its own (<Paddock home>/browser/profile, apart from the
// person's everyday browser) and Chrome's DevTools protocol on a loopback
// port. People sign in to sites in its window once; the profile keeps the
// logins, and every agent session on this machine reaches the browser
// through the `browser` MCP server (Microsoft's Playwright MCP attached
// over CDP, see mcp.go).
//
// It starts on demand (an agent's first browser tool call, or Open in the
// app's Browser page), is reused while it answers on its port, and is
// started again after the person closes it. The Hub stops it after
// IdleStop unused and when the Hub exits (lifetime.go).
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/netproxy"
)

// DefaultPort is the loopback port of the browser's DevTools protocol.
const DefaultPort = 9333

// EnvPath names a browser executable to use instead of looking for one.
const EnvPath = "PADDOCK_BROWSER"

// ErrNotInstalled is returned when no Chromium-family browser is found.
var ErrNotInstalled = errors.New("no Chrome, Edge, Chromium or Brave is installed on this machine: install one (for example Google Chrome) to let agents use a browser")

// Settings are the browser's settings, <Paddock home>/browser/settings.json.
type Settings struct {
	// Agents gives agent sessions the `browser` MCP server; nil is on.
	Agents *bool `json:"agents,omitempty"`
	// Port is the DevTools port; 0 is DefaultPort.
	Port int `json:"port,omitempty"`
	// ControlOverlay draws the controlled-page border, Stop button, and click
	// ripple while an agent drives a tab; nil is on.
	ControlOverlay *bool `json:"control_overlay,omitempty"`
	// HumanLike adds gentle natural pacing between interactive agent actions
	// so page transitions stay readable; nil is off.
	HumanLike *bool `json:"human_like,omitempty"`
	// Mode selects "dedicated" (Paddock's isolated Chrome profile, default)
	// or "extension" (user's everyday Chrome via Paddock tab-group extension).
	Mode string `json:"mode,omitempty"`
	// IdleMinutes is how long the browser may run unused before the Hub
	// stops it; 0 is DefaultIdleStop, below 0 never.
	IdleMinutes int `json:"idle_minutes,omitempty"`
}

// EffectiveMode returns ModeExtension when configured, else ModeDedicated.
func (s Settings) EffectiveMode() string {
	if s.Mode == ModeExtension {
		return ModeExtension
	}
	return ModeDedicated
}

// AgentsOn reports whether agents get the browser.
func (s Settings) AgentsOn() bool { return s.Agents == nil || *s.Agents }

// OverlayOn reports whether controlled tabs display the border, Stop button,
// and click ripple.
func (s Settings) OverlayOn() bool { return s.ControlOverlay == nil || *s.ControlOverlay }

// HumanLikeOn reports whether gentle human-like pacing is enabled.
func (s Settings) HumanLikeOn() bool { return s.HumanLike != nil && *s.HumanLike }

// Browser is the browser of one Paddock home.
type Browser struct {
	Home     string // Paddock's home (config.Home())
	Settings Settings
	// Args are added to the browser's command line (tests: --headless=new).
	Args []string
	// Find locates the browser; nil is Find.
	Find func() (Install, error)
	// paceSleep overrides sleep duration in tests; nil uses a context-aware timer.
	paceSleep func(context.Context, time.Duration) error

	files *mcpFiles // the MCP server's own files (mcpfiles.go); nil outside it

	mu sync.Mutex // one launch at a time

	session string // the conversation whose tools MCPMain serves
}

// New reads the browser's settings under home.
func New(home string) *Browser {
	b := &Browser{Home: home}
	if data, err := os.ReadFile(b.settingsPath()); err == nil {
		_ = json.Unmarshal(data, &b.Settings)
	}
	return b
}

// Dir is the browser's directory, <home>/browser.
func (b *Browser) Dir() string { return filepath.Join(b.Home, "browser") }

// Profile is the browser's user data directory.
func (b *Browser) Profile() string { return filepath.Join(b.Dir(), "profile") }

func (b *Browser) settingsPath() string { return filepath.Join(b.Dir(), "settings.json") }

func (b *Browser) stopPath() string { return filepath.Join(b.Dir(), "stopped") }

// reloadSettings refreshes Settings from disk when present so long-running
// mcp-browser processes pick up live toggles from the app.
func (b *Browser) reloadSettings() {
	if data, err := os.ReadFile(b.settingsPath()); err == nil {
		var s Settings
		if json.Unmarshal(data, &s) == nil {
			b.Settings = s
		}
	}
}

// SaveSettings writes the settings.
func (b *Browser) SaveSettings(s Settings) error {
	if err := os.MkdirAll(b.Dir(), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(b.settingsPath(), append(data, '\n'), 0o600); err != nil {
		return err
	}
	b.Settings = s
	return nil
}

// Port is the DevTools port: the settings', else DefaultPort for the
// default Paddock home and one derived from the home for any other, so
// that two homes (a second Paddock, a test's) never share one browser.
func (b *Browser) Port() int {
	if b.Settings.Port > 0 {
		return b.Settings.Port
	}
	return HomePort(b.Home)
}

// HomePort is the DevTools port of a Paddock home without a port of its
// own: DefaultPort for the default home (~/.paddock, under any of its
// names), else one of the 500 after it, by a hash of the home's path.
func HomePort(home string) int {
	if home == "" || config.IsDefaultHome(home) {
		return DefaultPort
	}
	h := fnv.New32a()
	h.Write([]byte(filepath.Clean(home)))
	return DefaultPort + 1 + int(h.Sum32()%500)
}

// Endpoint is the DevTools HTTP endpoint: the extension bridge when in
// extension mode, else the dedicated Chrome DevTools port on 127.0.0.1.
func (b *Browser) Endpoint() string {
	if b.Settings.EffectiveMode() == ModeExtension {
		return b.ExtEndpoint()
	}
	return fmt.Sprintf("http://127.0.0.1:%d", b.Port())
}

// Install is an installed browser.
type Install struct {
	Name string // "Google Chrome", "Microsoft Edge", …
	Path string // its executable
}

// Installed finds the browser to use.
func (b *Browser) Installed() (Install, error) {
	if b.Find != nil {
		return b.Find()
	}
	return Find()
}

// Find looks for an installed Chromium-family browser: $PADDOCK_BROWSER,
// then Chrome, Edge, Chromium and Brave in their usual places.
func Find() (Install, error) {
	if p := os.Getenv(EnvPath); p != "" {
		if isFile(p) {
			return Install{Name: strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)), Path: p}, nil
		}
		return Install{}, fmt.Errorf("%s=%s: no such file", EnvPath, p)
	}
	for _, c := range Candidates(runtime.GOOS, os.Getenv) {
		if filepath.IsAbs(c.Path) {
			if isFile(c.Path) {
				return c, nil
			}
		} else if p, err := exec.LookPath(c.Path); err == nil {
			return Install{Name: c.Name, Path: p}, nil
		}
	}
	return Install{}, ErrNotInstalled
}

// Candidates are the places a browser is looked for on goos, in order;
// a Path not absolute is a command looked up on PATH. getenv reads the
// environment (HOME, ProgramFiles, LOCALAPPDATA).
func Candidates(goos string, getenv func(string) string) []Install {
	var out []Install
	switch goos {
	case "darwin":
		apps := []string{"/Applications"}
		if h := getenv("HOME"); h != "" {
			apps = append(apps, filepath.Join(h, "Applications"))
		}
		for _, a := range []struct{ name, bundle, exe string }{
			{"Google Chrome", "Google Chrome.app", "Google Chrome"},
			{"Microsoft Edge", "Microsoft Edge.app", "Microsoft Edge"},
			{"Chromium", "Chromium.app", "Chromium"},
			{"Brave", "Brave Browser.app", "Brave Browser"},
		} {
			for _, dir := range apps {
				out = append(out, Install{a.name, filepath.Join(dir, a.bundle, "Contents", "MacOS", a.exe)})
			}
		}
	case "windows":
		var roots []string
		for _, k := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
			if v := getenv(k); v != "" {
				roots = append(roots, v)
			}
		}
		for _, a := range []struct{ name, rel string }{
			{"Google Chrome", `Google\Chrome\Application\chrome.exe`},
			{"Microsoft Edge", `Microsoft\Edge\Application\msedge.exe`},
			{"Chromium", `Chromium\Application\chrome.exe`},
			{"Brave", `BraveSoftware\Brave-Browser\Application\brave.exe`},
		} {
			for _, r := range roots {
				out = append(out, Install{a.name, r + `\` + a.rel})
			}
		}
	default:
		for _, a := range []struct{ name, cmd string }{
			{"Google Chrome", "google-chrome"}, {"Google Chrome", "google-chrome-stable"},
			{"Microsoft Edge", "microsoft-edge"}, {"Microsoft Edge", "microsoft-edge-stable"},
			{"Chromium", "chromium"}, {"Chromium", "chromium-browser"},
			{"Brave", "brave-browser"}, {"Brave", "brave"},
		} {
			out = append(out, Install{a.name, a.cmd})
		}
	}
	return out
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// Version is the browser's /json/version.
type Version struct {
	Browser   string `json:"Browser"`
	UserAgent string `json:"User-Agent"`
	WebSocket string `json:"webSocketDebuggerUrl"`
}

var hc = &http.Client{Timeout: 5 * time.Second}

func (b *Browser) get(ctx context.Context, path string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", b.Endpoint()+path, nil)
	if err != nil {
		return err
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("browser: %s: %s", path, res.Status)
	}
	if v == nil {
		return nil
	}
	return json.Unmarshal(data, v)
}

// Running reports the browser answering on its port (nil when not).
func (b *Browser) Running(ctx context.Context) *Version {
	var v Version
	if err := b.get(ctx, "/json/version", &v); err != nil || v.WebSocket == "" {
		return nil
	}
	return &v
}

// Ensure starts the browser unless it is running, and waits until it
// answers. In extension mode it checks the connected Chrome extension instead
// of launching a separate Chrome profile.
//
// Every call counts as a use of the browser (MarkUsed): the Hub stops it
// only after a while without one.
func (b *Browser) Ensure(ctx context.Context) error { return b.EnsureWith(ctx, nil) }

// EnsureWith is Ensure that tells waiting, when set, when it waits for
// the extension to check in (extension mode; up to extWakeWait).
func (b *Browser) EnsureWith(ctx context.Context, waiting func(string)) error {
	if b.Settings.EffectiveMode() == ModeExtension {
		return b.waitExtension(ctx, waiting)
	}
	b.MarkUsed()
	if b.Running(ctx) != nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Running(ctx) != nil {
		return nil
	}
	inst, err := b.Installed()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(b.Profile(), 0o700); err != nil {
		return err
	}
	TidyProfile(b.Profile()) // profiletidy.go: caches Chrome makes again
	cmd := exec.Command(inst.Path, b.launchArgs()...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", inst.Name, err)
	}
	b.writePID(cmd.Process.Pid)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("%s did not start (no answer on %s)", inst.Name, b.Endpoint())
		case err := <-exited:
			// A browser already running on this profile takes the launch
			// over and the new process exits at once: keep waiting for
			// the port a little, then give up.
			b.forgetPID(cmd.Process.Pid)
			if b.waitUp(ctx, 3*time.Second) {
				return nil
			}
			if err == nil {
				err = errors.New("it exited")
			}
			return fmt.Errorf("%s did not start: %v", inst.Name, err)
		case <-tick.C:
			if b.Running(ctx) != nil {
				return nil
			}
		}
	}
}

func (b *Browser) waitUp(ctx context.Context, d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if b.Running(ctx) != nil {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// DiskCacheSize caps Chrome's disk cache in the profile, in bytes.
const DiskCacheSize = 100 << 20

// launchArgs is the browser's command line.
func (b *Browser) launchArgs() []string {
	args := []string{
		"--user-data-dir=" + b.Profile(),
		fmt.Sprintf("--remote-debugging-port=%d", b.Port()),
		"--remote-debugging-address=127.0.0.1",
		"--no-first-run",
		"--no-default-browser-check",
		// Chrome's own cache in the profile stops at 100 MB (unbounded,
		// it grows to a share of the free disk).
		fmt.Sprintf("--disk-cache-size=%d", DiskCacheSize),
	}
	// Chrome reads one --disable-features: the browser's own (b.Args)
	// joins the list rather than replacing it
	off := slices.Clone(noDownloads)
	extra := slices.Clone(b.Args)
	extra = slices.DeleteFunc(extra, func(a string) bool {
		v, ok := strings.CutPrefix(a, "--disable-features=")
		if ok {
			off = append(off, strings.Split(v, ",")...)
		}
		return ok
	})
	args = append(args, "--disable-features="+strings.Join(off, ","))
	// A machine with no screen (a server): no window to open. The tabs
	// are seen and used through the remote viewer (view.go).
	if NoDisplay() && !slices.ContainsFunc(b.Args, func(a string) bool { return strings.HasPrefix(a, "--headless") }) {
		args = append(args, "--headless=new", "--window-size=1280,800")
	}
	return append(append(args, netproxy.ChromeArgs()...), extra...) // this machine's proxy setting
}

// Tab is an open page of the browser (/json/list).
type Tab struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	WebSocket string `json:"webSocketDebuggerUrl"`
}

// Tabs lists the browser's open pages.
func (b *Browser) Tabs(ctx context.Context) ([]Tab, error) {
	var all []Tab
	if err := b.get(ctx, "/json/list", &all); err != nil {
		return nil, err
	}
	var out []Tab
	for _, t := range all {
		if t.Type == "page" {
			out = append(out, t)
		}
	}
	return out, nil
}

// Activate brings a tab, and its window, to the front (a use).
func (b *Browser) Activate(ctx context.Context, id string) error {
	b.MarkUsed()
	return b.get(ctx, "/json/activate/"+url.PathEscape(id), nil)
}

// Open starts the browser if needed and brings it to the front.
func (b *Browser) Open(ctx context.Context) error {
	if err := b.Ensure(ctx); err != nil {
		return err
	}
	tabs, err := b.Tabs(ctx)
	if err != nil {
		return err
	}
	if len(tabs) == 0 {
		var t Tab
		req, err := http.NewRequestWithContext(ctx, "PUT", b.Endpoint()+"/json/new?about:blank", nil)
		if err != nil {
			return err
		}
		res, err := hc.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if err := json.NewDecoder(res.Body).Decode(&t); err != nil {
			return err
		}
		tabs = []Tab{t}
	}
	return b.Activate(ctx, tabs[0].ID)
}
