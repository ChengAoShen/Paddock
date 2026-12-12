package acp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// DefaultOutputLimit caps a terminal's kept output when the agent sets no
// limit.
const DefaultOutputLimit = 1 << 20

// terminal is a command the agent runs through terminal/create. Output is
// stdout and stderr together; past the limit the oldest bytes are dropped.
type terminal struct {
	session string
	cmd     *exec.Cmd
	job     *proc.Job
	limit   int

	mu        sync.Mutex
	buf       []byte
	truncated bool
	exit      *ExitStatus
	done      chan struct{}

	// watch gets the output as it comes, in pieces (see flush); pend is
	// what it has not had yet.
	watch func(out string, exit *ExitStatus)
	pend  []byte
	timer *time.Timer
}

// watchEvery is how often a watched terminal's new output is handed on.
const watchEvery = 200 * time.Millisecond

func (t *terminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.watch != nil {
		t.pend = append(t.pend, p...)
		if t.timer == nil {
			t.timer = time.AfterFunc(watchEvery, func() { t.flush(nil) })
		}
	}
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.limit; over > 0 {
		// Cut at a character boundary.
		for over < len(t.buf) && !utf8.RuneStart(t.buf[over]) {
			over++
		}
		t.buf = append(t.buf[:0], t.buf[over:]...)
		t.truncated = true
	}
	return len(p), nil
}

// flush hands the watcher the output since the last time: whole
// characters only, until the end (exit is set then).
func (t *terminal) flush(exit *ExitStatus) {
	t.mu.Lock()
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	n := len(t.pend)
	if exit == nil {
		// Keep back a character that is still arriving.
		for i := 1; i <= utf8.UTFMax && i <= n; i++ {
			if b := t.pend[n-i]; utf8.RuneStart(b) {
				if !utf8.FullRune(t.pend[n-i:]) {
					n -= i
				}
				break
			}
		}
	}
	out := string(t.pend[:n])
	t.pend = append(t.pend[:0], t.pend[n:]...)
	watch := t.watch
	t.mu.Unlock()
	if watch != nil && (out != "" || exit != nil) {
		watch(out, exit)
	}
}

func (t *terminal) output() TerminalOutputResponse {
	t.mu.Lock()
	defer t.mu.Unlock()
	return TerminalOutputResponse{Output: string(t.buf), Truncated: t.truncated, ExitStatus: t.exit}
}

// terminals holds a client's running terminals.
type terminals struct {
	mu   sync.Mutex
	next atomic.Int64
	m    map[string]*terminal
	// watch, when set, gets every terminal's output as it comes.
	watch func(session, id, out string, exit *ExitStatus)
}

func (ts *terminals) create(root string, req CreateTerminalRequest) (string, error) {
	dir := root
	if req.Cwd != "" {
		d, err := Confine(root, req.Cwd)
		if err != nil {
			return "", err
		}
		dir = d
	}
	limit := DefaultOutputLimit
	if req.OutputByteLimit != nil && *req.OutputByteLimit > 0 {
		limit = int(min(*req.OutputByteLimit, 64<<20))
	}
	cmd := proc.Hide(exec.Command(req.Command, req.Args...))
	cmd.Dir = dir
	cmd.Env = os.Environ()
	for _, e := range req.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	t := &terminal{session: req.SessionID, cmd: cmd, limit: limit, done: make(chan struct{})}
	id := "term-" + strconv.FormatInt(ts.next.Add(1), 10)
	if w := ts.watch; w != nil {
		t.watch = func(out string, exit *ExitStatus) { w(req.SessionID, id, out, exit) }
	}
	cmd.Stdout, cmd.Stderr = t, t
	cmd.WaitDelay = 2 * time.Second // do not hang on pipes a stray grandchild keeps open
	setGroup(cmd)
	if err := cmd.Start(); err != nil {
		return "", &RPCError{Code: CodeInternal, Message: fmt.Sprintf("start %s: %v", req.Command, err)}
	}
	t.job = proc.TrackProcess(cmd.Process.Pid)
	go func() {
		err := cmd.Wait()
		_ = t.job.Close()
		st := &ExitStatus{}
		var ee *exec.ExitError
		switch {
		case err == nil:
			code := 0
			st.ExitCode = &code
		case errors.As(err, &ee):
			if sig := exitSignal(ee); sig != "" {
				st.Signal = &sig
			} else {
				code := ee.ExitCode()
				st.ExitCode = &code
			}
		default:
			msg := err.Error()
			st.Signal = &msg
		}
		t.mu.Lock()
		t.exit = st
		t.mu.Unlock()
		t.flush(st)
		close(t.done)
	}()
	ts.mu.Lock()
	if ts.m == nil {
		ts.m = map[string]*terminal{}
	}
	ts.m[id] = t
	ts.mu.Unlock()
	return id, nil
}

func (ts *terminals) get(session, id string) (*terminal, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t := ts.m[id]
	if t == nil || t.session != session {
		return nil, &RPCError{Code: CodeNotFound, Message: "no terminal " + id}
	}
	return t, nil
}

func (ts *terminals) wait(ctx context.Context, session, id string) (*ExitStatus, error) {
	t, err := ts.get(session, id)
	if err != nil {
		return nil, err
	}
	select {
	case <-t.done:
		return t.output().ExitStatus, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (ts *terminals) kill(session, id string) error {
	t, err := ts.get(session, id)
	if err != nil {
		return err
	}
	select {
	case <-t.done:
	default:
		stopGroup(t.cmd, t.job, killGroup)
	}
	return nil
}

func (ts *terminals) release(session, id string) error {
	if err := ts.kill(session, id); err != nil {
		return err
	}
	ts.mu.Lock()
	delete(ts.m, id)
	ts.mu.Unlock()
	return nil
}

// closeAll kills every terminal (when the client closes).
func (ts *terminals) closeAll() {
	ts.mu.Lock()
	all := ts.m
	ts.m = nil
	ts.mu.Unlock()
	for _, t := range all {
		select {
		case <-t.done:
		default:
			stopGroup(t.cmd, t.job, killGroup)
		}
	}
}
