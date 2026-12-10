package claudebridge

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// RunMode is how an account's Claude Code runs actually ran, as its latest
// run started: what Paddock asked (Options.Mode) is not always what ran.
type RunMode struct {
	// Mode is ModeInteractive or ModePrint.
	Mode string `json:"mode"`
	// Streaming: an interactive run streams replies as Anthropic sends
	// them (the tap is on); without it each message is told whole.
	Streaming bool `json:"streaming,omitempty"`
	// Why the run is -p, or why an interactive one doesn't stream; "" when
	// it is what was asked and streams.
	Why string `json:"why,omitempty"`
	// Version is the Claude Code that ran ("" when it couldn't be read).
	Version string    `json:"version,omitempty"`
	At      time.Time `json:"at"`
}

// NotePrint is the page's line for an account whose runs fell back to -p.
const NotePrint = "Running in -p mode, which uses more of the plan"

// Note is one plain line for the page, "" when nothing is worth saying:
// a -p run where the interactive mode was asked, which costs more of the
// plan's allowance. Why says the reason.
func (m RunMode) Note() string {
	if m.Mode == ModePrint && m.Why != "" && m.Why != whyPrintChosen {
		return NotePrint
	}
	return ""
}

// why a run is what it is
const (
	whyPrintChosen = "print mode is set"
	whyImages      = "the conversation has images"
	whyNoTap       = "this Claude Code loads no tap, so replies arrive a whole message at a time"
	whyStalled     = "the interactive mode stalled waiting on a tool call"
	whyUntaken     = "the interactive mode didn't take the message pasted into it"
)

// tuiFailure is an account's interactive mode failing to start, or a run
// of it stalling: the account runs -p until then, or until Claude Code's
// version changes. times is how many times it failed since it last worked.
type tuiFailure struct {
	version string
	until   time.Time
	why     string
	times   int
}

// tuiBackoff is how long an account runs -p after its interactive mode
// failed once, twice, three times and more since it last worked: each
// failure keeps it on -p longer, and a reply the interactive mode gives
// starts the count again (tuiWorked).
var tuiBackoff = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute}

// clock is the bridge's time for its backoff (a test's to set).
var clock = time.Now

// tuiFailed keeps that the account's interactive mode failed on version,
// and says for how long the account runs -p.
func (b *Bridge) tuiFailed(configDir, version, why string) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	f := b.tuiDown[configDir]
	if f.version != version {
		f = tuiFailure{}
	}
	d := tuiBackoff[min(f.times, len(tuiBackoff)-1)]
	b.tuiDown[configDir] = tuiFailure{version: version, until: clock().Add(d), why: why, times: f.times + 1}
	return d
}

// tuiWorked forgets the account's failures: its interactive mode gave a
// reply.
func (b *Bridge) tuiWorked(configDir string) {
	b.mu.Lock()
	delete(b.tuiDown, configDir)
	b.mu.Unlock()
}

// imagesOffFor is how long an account's turns with images run as -p after
// its interactive mode didn't take an image pasted into it (magpie's
// unpastedFor): a terminal that doesn't pass a paste through stays so, and
// each try costs a Claude Code's start and pasteWait.
const imagesOffFor = 12 * time.Hour

// imagesFailed keeps that the account's interactive mode didn't take an
// image on version.
func (b *Bridge) imagesFailed(configDir, version string) {
	b.mu.Lock()
	b.imagesDown[configDir] = tuiFailure{version: version, until: clock().Add(imagesOffFor), why: whyImages}
	b.mu.Unlock()
}

// imagesOff says the account's turns with images run as -p for now.
func (b *Bridge) imagesOff(configDir, version string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, ok := b.imagesDown[configDir]
	return ok && f.version == version && clock().Before(f.until)
}

// tuiResting is why the account runs -p for now after its interactive
// mode failed on version, "" when it is to be tried.
func (b *Bridge) tuiResting(configDir, version string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, ok := b.tuiDown[configDir]
	if ok && f.version == version && clock().Before(f.until) {
		return f.why
	}
	return ""
}

// RunModeOf is how the latest run of the account at configDir ran; false
// when it has had none since the bridge started.
func (b *Bridge) RunModeOf(configDir string) (RunMode, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m, ok := b.modes[configDir]
	return m, ok
}

func (b *Bridge) setMode(configDir string, m RunMode) {
	m.At = time.Now()
	b.mu.Lock()
	b.modes[configDir] = m
	b.mu.Unlock()
}

// versions caches what `claude --version` said, by the binary's resolved
// path, size and time (and the bridge's own environment, as tests' fakes
// tell the version they are told).
var versions sync.Map

var versionRe = regexp.MustCompile(`\b\d+\.\d+\.\d+\S*`)

// version is the version of the Claude Code at bin, "" when it can't be
// read. A native install's binary is named for its version; another is
// asked, once for each build of it.
func (b *Bridge) version(bin string) string {
	path, err := filepath.EvalSymlinks(bin)
	if err != nil {
		path = bin
	}
	if v := filepath.Base(path); versionRe.FindString(v) == v {
		return v
	}
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	key := fmt.Sprintf("%s|%d|%d|%q", path, fi.ModTime().UnixNano(), fi.Size(), b.opt.Env)
	if v, ok := versions.Load(key); ok {
		return v.(string)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, bin, "--version"))
	cmd.Env = cleanEnv(os.Environ(), b.opt.Env, "")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	v := versionRe.FindString(string(out))
	versions.Store(key, v)
	return v
}
