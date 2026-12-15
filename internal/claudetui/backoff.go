package claudetui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"paddock/internal/proc"
)

// Modes a Claude Code run can be: its interactive mode, or -p.
const (
	ModeInteractive = "interactive"
	ModePrint       = "print"
)

// RunMode is how an account's Claude Code runs actually ran, as its latest
// run started: what Paddock asked is not always what ran.
type RunMode struct {
	// Mode is ModeInteractive or ModePrint.
	Mode string `json:"mode"`
	// Streaming: an interactive run streams replies as Anthropic sends
	// them; without it each message is told whole.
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

// WhyPrintChosen is why a run is -p when -p was asked for.
const WhyPrintChosen = "print mode is set"

// Note is one plain line for the page, "" when nothing is worth saying:
// a -p run where the interactive mode was asked, which costs more of the
// plan's allowance. Why says the reason.
func (m RunMode) Note() string {
	if m.Mode == ModePrint && m.Why != "" && m.Why != WhyPrintChosen {
		return NotePrint
	}
	return ""
}

// Steps is how long an account runs -p after its interactive mode failed
// once, twice, three times and more since it last worked: each failure
// keeps it on -p longer, and a reply the interactive mode gives starts the
// count again (Backoff.Worked).
var Steps = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute}

// Clock is the backoff's time (a test's to set).
var Clock = time.Now

// failure is an account's interactive mode failing: the account runs -p
// until then, or until Claude Code's version changes. Times is how many
// times it failed since it last worked.
type failure struct {
	Version string    `json:"version"`
	Until   time.Time `json:"until"`
	Why     string    `json:"why"`
	Times   int       `json:"times"`
}

// Backoff keeps, by account (its config folder), when its interactive
// mode failed. With a path it is kept in that file, for every process that
// runs the account's sessions (each direct session's driver is a process
// of its own); without, in memory.
type Backoff struct {
	mu   sync.Mutex
	path string
	down map[string]failure
	last map[string]RunMode
}

// NewBackoff keeps failures in the file at path ("" in memory).
func NewBackoff(path string) *Backoff {
	return &Backoff{path: path, down: map[string]failure{}, last: map[string]RunMode{}}
}

type backoffFile struct {
	Down map[string]failure `json:"down,omitempty"`
	Last map[string]RunMode `json:"last,omitempty"`
}

// load reads the file, when there is one. Callers hold b.mu.
func (b *Backoff) load() {
	if b.path == "" {
		return
	}
	var f backoffFile
	if raw, err := os.ReadFile(b.path); err == nil && json.Unmarshal(raw, &f) == nil {
		b.down, b.last = f.Down, f.Last
	}
	if b.down == nil {
		b.down = map[string]failure{}
	}
	if b.last == nil {
		b.last = map[string]RunMode{}
	}
}

// save writes the file. Callers hold b.mu.
func (b *Backoff) save() {
	if b.path == "" {
		return
	}
	raw, _ := json.MarshalIndent(backoffFile{Down: b.down, Last: b.last}, "", " ")
	_ = os.MkdirAll(filepath.Dir(b.path), 0o700)
	tmp := fmt.Sprintf("%s.%d.tmp", b.path, os.Getpid())
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, b.path)
	}
}

// Failed keeps that the account's interactive mode failed on version, and
// says for how long the account runs -p.
func (b *Backoff) Failed(account, version, why string) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.load()
	f := b.down[account]
	if f.Version != version {
		f = failure{}
	}
	d := Steps[min(f.Times, len(Steps)-1)]
	b.down[account] = failure{Version: version, Until: Clock().Add(d), Why: why, Times: f.Times + 1}
	b.save()
	return d
}

// Worked forgets the account's failures: its interactive mode gave a reply.
func (b *Backoff) Worked(account string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.load()
	if _, ok := b.down[account]; !ok {
		return
	}
	delete(b.down, account)
	b.save()
}

// Resting is why the account runs -p for now after its interactive mode
// failed on version, "" when it is to be tried.
func (b *Backoff) Resting(account, version string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.load()
	f, ok := b.down[account]
	if ok && f.Version == version && Clock().Before(f.Until) {
		return f.Why
	}
	return ""
}

// Ran keeps how the account's latest run ran.
func (b *Backoff) Ran(account string, m RunMode) {
	m.At = time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.load()
	b.last[account] = m
	b.save()
}

// Last is how the account's latest run ran; false when none is known.
func (b *Backoff) Last(account string) (RunMode, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.load()
	m, ok := b.last[account]
	return m, ok
}

// versions caches what `claude --version` said, by the binary's resolved
// path, size and time and the environment it was asked in.
var versions sync.Map

var versionRe = regexp.MustCompile(`\b\d+\.\d+\.\d+\S*`)

// Version is the version of the Claude Code at bin, "" when it can't be
// read. A native install's binary is named for its version; another is
// asked, once for each build of it, in env.
func Version(bin string, env []string) string {
	if p, err := exec.LookPath(bin); err == nil {
		bin = p
	}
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
	key := fmt.Sprintf("%s|%d|%d|%q", path, fi.ModTime().UnixNano(), fi.Size(), env)
	if v, ok := versions.Load(key); ok {
		return v.(string)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, bin, "--version"))
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	v := versionRe.FindString(string(out))
	versions.Store(key, v)
	return v
}
