package agentd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// agent.log rotates at its cap: at most the file and one older part stay,
// and a file already past the cap is rotated when opened again.
func TestAgentLogCapped(t *testing.T) {
	defer func(n int64) { agentLogMax = n }(agentLogMax)
	agentLogMax = 100
	path := filepath.Join(t.TempDir(), "agent.log")
	l, err := openAgentLog(path)
	if err != nil {
		t.Fatal(err)
	}
	line := bytes.Repeat([]byte("x"), 30)
	for range 10 {
		if _, err := l.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	l.Close()
	for _, p := range []string{path, path + ".1"} {
		fi, err := os.Stat(p)
		if err != nil || fi.Size() > agentLogMax {
			t.Errorf("%s: %v %v", p, fi, err)
		}
	}
	if _, err := l.Write(line); err != nil {
		t.Error("a write after close must not fail the agent's pipe")
	}

	_ = os.WriteFile(path, bytes.Repeat([]byte("y"), 150), 0o600)
	l, _ = openAgentLog(path)
	l.Close()
	if fi, _ := os.Stat(path); fi.Size() != 0 {
		t.Errorf("an oversized log was not rotated on open: %d", fi.Size())
	}
}

// Removing a session forgets when it was last viewed.
func TestViewersForget(t *testing.T) {
	var v viewers
	v.add("s1", 1)
	v.add("s1", -1)
	v.add("s2", 1)
	v.forget("s1")
	if _, ok := v.last["s1"]; ok || len(v.last) != 1 || v.open["s2"] != 1 {
		t.Errorf("open %v last %v", v.open, v.last)
	}
}
