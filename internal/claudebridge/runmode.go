package claudebridge

import (
	"context"
	"fmt"
	"os"
	"os/exec"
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
)

// tuiFailure is an account's interactive mode failing to start: the
// account runs -p until then, or until Claude Code's version changes.
type tuiFailure struct {
	version string
	until   time.Time
	why     string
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
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Env = cleanEnv(os.Environ(), b.opt.Env, "")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	v := versionRe.FindString(string(out))
	versions.Store(key, v)
	return v
}
