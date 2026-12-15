package agentd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// writerProcEnv makes the test binary the second process of
// TestSealWhileAnotherProcessWrites: it writes the session's log as a
// `paddock run` does, through a log it holds open, and through Append.
const writerProcEnv = "PADDOCK_TEST_LOG_WRITER"

func writeFromAnotherProcess(root string) int {
	n, _ := strconv.Atoi(os.Getenv(writerProcEnv + "_N"))
	s, err := NewStore(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	l, _, err := s.openLog("s1")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	data, _ := json.Marshal(map[string]string{"text": "a line written by another process"})
	for i := 1; i <= n; i++ {
		e := Event{Seq: int64(i), Session: "s1", Kind: EventStatus, Data: data}
		if i%3 == 0 { // now and then without the open log
			if err := s.Append("s1", e); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			continue
		}
		b, _ := json.Marshal(e)
		if err := l.write(e.Kind, append(b, '\n')); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if err := l.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// Another process writes the log, through a file it holds open from
// before the seals, while this one seals it again and again: no line is
// lost or repeated (the log's lock, loglock.go).
func TestSealWhileAnotherProcessWrites(t *testing.T) {
	smallFrames(t, 2<<10)
	root := t.TempDir()
	s, _ := NewStore(root)
	if err := s.Save(Meta{ID: "s1", Status: StatusExited}); err != nil {
		t.Fatal(err)
	}
	const n = 3000
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), writerProcEnv+"="+root, writerProcEnv+"_N="+strconv.Itoa(n))
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	seals, busy := 0, 0
	var werr error
loop:
	for {
		select {
		case werr = <-done:
			break loop
		default:
		}
		if _, err := os.Stat(filepath.Join(s.Dir("s1"), logTail)); err != nil {
			continue
		}
		switch _, err := s.seal("s1"); err {
		case nil:
			seals++
		case errLogOpen:
			busy++
		}
	}
	if werr != nil {
		t.Fatalf("the writing process: %v", werr)
	}
	s.seal("s1")
	onceEach(t, "after another process's writes and seals", readsOf(t, s, "s1", 0).all, n)
	if seals < 2 {
		t.Fatalf("only %d seals ran during the writes", seals)
	}
	t.Logf("%d seals (%d times the log was being written) during %d writes from another process", seals, busy, n)
}
