package agentd

import (
	"bytes"
	"io"
	"sync"
	"time"
)

// Terminals (docs/archive/CONCEPTS-愿景-2026-11.md §7): programs agentd runs in a
// pseudo-terminal for a session — the agent's own interface (terminal
// mode) or a shell in the session's working directory. A terminal keeps
// running with no viewer attached; viewers attach (any number, read-only
// or not), get the recent output first, and detach without stopping it.

// Terminal names and kinds.
const (
	TermAgent = "agent" // the agent's own interface; one per session
	TermShell = "shell" // a shell in the session's directory
)

// DefaultScrollback is how much recent output a terminal keeps for
// viewers that attach later.
const DefaultScrollback = 1 << 20

// TermInfo describes a terminal.
type TermInfo struct {
	Session string   `json:"session"`
	Name    string   `json:"name"` // "agent", "shell", or another shell's name
	Kind    string   `json:"kind"` // agent | shell
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Dir     string   `json:"dir"`
	PID     int      `json:"pid,omitempty"`
	Cols    int      `json:"cols"`
	Rows    int      `json:"rows"`
	// Resumed is the agent's conversation the agent terminal continues
	// (its ACP session id), when it was resumed.
	Resumed  string     `json:"resumed,omitempty"`
	Started  time.Time  `json:"started"`
	Running  bool       `json:"running"`
	Exited   *time.Time `json:"exited,omitempty"`
	ExitCode *int       `json:"exit_code,omitempty"`
	Viewers  int        `json:"viewers"`
}

// ptySpec is a program to start in a pseudo-terminal.
type ptySpec struct {
	Command    string
	Args, Env  []string
	Dir        string
	Cols, Rows int
}

// ptyProc is a running program in a pseudo-terminal (pty_unix.go,
// pty_windows.go).
type ptyProc interface {
	io.ReadWriter
	Resize(cols, rows int) error
	// Redraw asks a full-screen program to repaint (a viewer attached).
	Redraw()
	Pid() int
	// Kill hangs the program up, and kills it if it is still there
	// after grace.
	Kill(grace time.Duration)
	Done() <-chan struct{}
	ExitCode() int
	Close() error
}

// Term is a running (or finished) terminal.
type Term struct {
	p   ptyProc
	max int

	mu      sync.Mutex
	info    TermInfo
	buf     []byte
	trimmed bool
	viewers map[*termViewer]struct{}
	ended   bool // the program exited (set before onExit runs)
	killed  bool
	onExit  func(t *Term, killed bool)
	exited  chan struct{} // closed once onExit has run
}

type termMsg struct {
	ctrl bool
	b    []byte
}

// termViewer is one attached viewer.
type termViewer struct {
	t        *Term
	readonly bool
	ch       chan termMsg
	gone     bool
}

func newTerm(info TermInfo, p ptyProc, max int, onExit func(*Term, bool)) *Term {
	if max <= 0 {
		max = DefaultScrollback
	}
	info.PID, info.Running = p.Pid(), true
	t := &Term{p: p, max: max, info: info, viewers: map[*termViewer]struct{}{}, onExit: onExit, exited: make(chan struct{})}
	read := make(chan struct{})
	go func() {
		defer close(read)
		b := make([]byte, 32<<10)
		for {
			n, err := p.Read(b)
			if n > 0 {
				t.output(b[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		<-p.Done()
		// Let the reader take what the program wrote last; a child that
		// keeps the terminal open must not hold the exit up.
		select {
		case <-read:
		case <-time.After(500 * time.Millisecond):
		}
		_ = p.Close()
		t.finish()
	}()
	return t
}

func (t *Term) output(b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if over := len(t.buf) - t.max; over > 0 {
		// Drop the oldest output, keeping whole lines where possible.
		cut := over
		if i := bytes.IndexByte(t.buf[over:min(len(t.buf), over+4096)], '\n'); i >= 0 {
			cut = over + i + 1
		}
		t.buf = append(t.buf[:0], t.buf[cut:]...)
		t.trimmed = true
	}
	for v := range t.viewers {
		t.sendLocked(v, termMsg{b: append([]byte(nil), b...)})
	}
}

// sendLocked hands a viewer a message; a viewer too slow to take it is
// dropped (it reattaches and gets the scrollback).
func (t *Term) sendLocked(v *termViewer, m termMsg) {
	select {
	case v.ch <- m:
	default:
		t.dropLocked(v)
	}
}

func (t *Term) dropLocked(v *termViewer) {
	if !v.gone {
		v.gone = true
		delete(t.viewers, v)
		close(v.ch)
	}
}

func (t *Term) finish() {
	code := t.p.ExitCode()
	now := time.Now().UTC()
	t.mu.Lock()
	t.ended = true
	t.info.Running, t.info.Exited, t.info.ExitCode = false, &now, &code
	killed, onExit := t.killed, t.onExit
	exit := termControl{T: "exit", Code: &code}
	for v := range t.viewers {
		t.sendLocked(v, termMsg{ctrl: true, b: exit.json()})
		t.dropLocked(v)
	}
	t.mu.Unlock()
	if onExit != nil {
		onExit(t, killed)
	}
	close(t.exited)
}

// Info describes the terminal now.
func (t *Term) Info() TermInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	info := t.info
	info.Viewers = len(t.viewers)
	return info
}

// Running reports whether the program has not exited yet.
func (t *Term) Running() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.ended
}

// attach adds a viewer. It returns the recent output to show first; the
// viewer's channel carries what follows, with nothing lost in between.
// The channel closes when the program exits (after an exit message) or
// the viewer is dropped.
func (t *Term) attach(readonly bool) (*termViewer, []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	replay := t.buf
	if t.trimmed {
		// Start at a line, not inside an escape sequence cut in half.
		if i := bytes.IndexByte(replay[:min(len(replay), 4096)], '\n'); i >= 0 {
			replay = replay[i+1:]
		}
	}
	replay = append([]byte(nil), replay...)
	v := &termViewer{t: t, readonly: readonly, ch: make(chan termMsg, 1024)}
	if t.ended {
		code := -1
		if t.info.ExitCode != nil {
			code = *t.info.ExitCode
		}
		v.ch <- termMsg{ctrl: true, b: termControl{T: "exit", Code: &code}.json()}
		v.gone = true
		close(v.ch)
		return v, replay
	}
	t.viewers[v] = struct{}{}
	return v, replay
}

func (v *termViewer) detach() {
	v.t.mu.Lock()
	defer v.t.mu.Unlock()
	v.t.dropLocked(v)
}

// Write sends input to the program.
func (t *Term) Write(b []byte) (int, error) {
	if !t.Running() {
		return 0, io.ErrClosedPipe
	}
	return t.p.Write(b)
}

// Resize sets the terminal's size; other viewers are told.
func (t *Term) Resize(cols, rows int, from *termViewer) error {
	if cols <= 0 || rows <= 0 || cols > 1000 || rows > 1000 {
		return nil
	}
	t.mu.Lock()
	same := t.info.Cols == cols && t.info.Rows == rows
	t.mu.Unlock()
	if same {
		return nil
	}
	if err := t.p.Resize(cols, rows); err != nil {
		return err
	}
	t.mu.Lock()
	t.info.Cols, t.info.Rows = cols, rows
	msg := termControl{T: "resize", Cols: cols, Rows: rows}.json()
	for v := range t.viewers {
		if v != from {
			t.sendLocked(v, termMsg{ctrl: true, b: msg})
		}
	}
	t.mu.Unlock()
	return nil
}

// Kill ends the program and waits until it is gone.
func (t *Term) Kill() {
	t.mu.Lock()
	ended := t.ended
	t.killed = true
	t.mu.Unlock()
	if !ended {
		t.p.Kill(3 * time.Second)
	}
	select {
	case <-t.exited:
	case <-time.After(10 * time.Second):
	}
}

// Done is closed once the program exited and its exit was handled.
func (t *Term) Done() <-chan struct{} { return t.exited }
