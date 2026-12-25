package claudetui

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Driver is a Claude Code's interactive mode being driven: its terminal,
// and what tells it that a message reached the session's transcript.
type Driver struct {
	T *Term
	// Listed closes once Claude Code has listed the tools of an MCP server
	// the run needs before its first message; nil when none is waited for.
	Listed <-chan struct{}
	// Images is the folder a message's images are written to, to be pasted
	// as their paths.
	Images string
	// Sent counts the messages typed in that reached the transcript; the
	// caller adds one for each it reads there (IsPrompt).
	Sent *Counter

	// imgMu guards the pasted images: the message sent and one sent while
	// it works end their own.
	imgMu   sync.Mutex
	nimages int
	pasted  []string
}

// NewDriver drives the Claude Code in t.
func NewDriver(t *Term, listed <-chan struct{}, images string) *Driver {
	return &Driver{T: t, Listed: listed, Images: images, Sent: NewCounter()}
}

// Counter is a count that tells when it grows.
type Counter struct {
	mu sync.Mutex
	n  int
	ch chan struct{}
}

func NewCounter() *Counter { return &Counter{ch: make(chan struct{}, 1)} }

// Add counts one more.
func (c *Counter) Add() {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	select {
	case c.ch <- struct{}{}:
	default:
	}
}

// N is the count.
func (c *Counter) N() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// Changed ticks when the count grew since it was last read.
func (c *Counter) Changed() <-chan struct{} { return c.ch }

// ResumeArgs are args resuming session sid rather than starting one.
func ResumeArgs(args []string, sid string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--session-id" && i+1 < len(args) {
			i++
			continue
		}
		if args[i] == "--resume" && i+1 < len(args) {
			i++
			continue
		}
		out = append(out, args[i])
	}
	return append(out, "--resume", sid)
}

// Env is env for a Claude Code in a terminal: without the terminal's size
// and kind, nor drop, in a terminal it can draw in, with extra.
func Env(env, extra []string, drop ...string) []string {
	out := make([]string, 0, len(env)+len(extra)+1)
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if k == "TERM" || k == "COLUMNS" || k == "LINES" || k == "BUN_OPTIONS" {
			continue
		}
		skip := false
		for _, d := range drop {
			skip = skip || k == d
		}
		if !skip {
			out = append(out, e)
		}
	}
	return append(append(out, extra...), "TERM=xterm-256color")
}

// NewSessionID is a random (v4) UUID, Claude Code's session id format.
func NewSessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// ConfigHome is the folder Claude Code keeps its state in for dir
// (CLAUDE_CONFIG_DIR; "" its default).
func ConfigHome(dir string) string {
	if dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// lastProject is the project folder a transcript was last found in, by
// projects folder: the bridge's runs all work in one folder, so theirs are.
var lastProject sync.Map

// FindTranscript is Transcript for one who asks again and again until it is
// written: it looks where the last one was found, and through every project
// folder only when all says so. A person's projects folder has thousands,
// and reading them all 20 times a second kept a core busy for as long as a
// run took to begin.
func FindTranscript(projects, sid string, all bool) string {
	if d, ok := lastProject.Load(projects); ok {
		f := filepath.Join(d.(string), sid+".jsonl")
		if _, err := os.Stat(f); err == nil {
			return f
		}
	}
	if !all {
		return ""
	}
	f := Transcript(projects, sid)
	if f != "" {
		lastProject.Store(projects, filepath.Dir(f))
	}
	return f
}

// Transcript is session sid's transcript under projects, "" while none is
// written.
func Transcript(projects, sid string) string {
	m, _ := filepath.Glob(filepath.Join(projects, "*", sid+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// IsPrompt says whether a user row is a message typed in, not a tool's
// result.
func IsPrompt(raw json.RawMessage) bool {
	var m struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil || len(m.Content) == 0 {
		return false
	}
	if m.Content[0] == '"' {
		return true
	}
	var blocks []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(m.Content, &blocks) != nil {
		return false
	}
	for _, b := range blocks {
		if b.Type == "tool_result" {
			return false
		}
	}
	return len(blocks) > 0
}
