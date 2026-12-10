package agentd

import (
	"os"
	"sync"
)

// agentLogMax caps a session's agent.log (the agent's stderr): past it the
// file becomes agent.log.1 (replacing the one before) and a new one
// begins, so a chatty agent keeps at most twice this on disk.
var agentLogMax int64 = 2 << 20

// cappedLog is a session's agent.log open for appending, rotated at
// agentLogMax. A file already past the cap is rotated when opened.
type cappedLog struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

func openAgentLog(path string) (*cappedLog, error) {
	l := &cappedLog{path: path}
	if fi, err := os.Stat(path); err == nil && fi.Size() >= agentLogMax {
		_ = os.Rename(path, path+".1")
	}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *cappedLog) open() error {
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.f, l.size = f, 0
	if fi, err := f.Stat(); err == nil {
		l.size = fi.Size()
	}
	return nil
}

func (l *cappedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return len(p), nil // closed: what comes after is dropped
	}
	if l.size > 0 && l.size+int64(len(p)) > agentLogMax {
		l.f.Close()
		l.f = nil
		_ = os.Rename(l.path, l.path+".1")
		if err := l.open(); err != nil {
			return len(p), nil // never fail the agent's stderr pipe
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

func (l *cappedLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}
