package acp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	limit   int

	mu        sync.Mutex
	buf       []byte
	truncated bool
	exit      *ExitStatus
	done      chan struct{}
}

func (t *terminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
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
	cmd := exec.Command(req.Command, req.Args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	for _, e := range req.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	t := &terminal{session: req.SessionID, cmd: cmd, limit: limit, done: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = t, t
	cmd.WaitDelay = 2 * time.Second // do not hang on pipes a stray grandchild keeps open
	setGroup(cmd)
	if err := cmd.Start(); err != nil {
		return "", &RPCError{Code: CodeInternal, Message: fmt.Sprintf("start %s: %v", req.Command, err)}
	}
	go func() {
		err := cmd.Wait()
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
		close(t.done)
	}()
	id := "term-" + strconv.FormatInt(ts.next.Add(1), 10)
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
		killGroup(t.cmd)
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
			killGroup(t.cmd)
		}
	}
}
