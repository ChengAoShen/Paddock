//go:build !windows

package agentd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The gateway a Hermes session made start is stopped with it; one the
// person runs (no --idle-exit), or one there before the session, is not.
func TestStopHermesGateway(t *testing.T) {
	reg, _ := LoadRegistry(t.TempDir())
	m, err := New(Options{Home: t.TempDir(), Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	home := t.TempDir()
	gateway := func(argv []string, started time.Time) *exec.Cmd {
		t.Helper()
		cmd := exec.Command("sleep", "30")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
		b, _ := json.Marshal(hermesGateway{PID: cmd.Process.Pid, Argv: argv, StartTime: float64(started.Unix())})
		if err := os.WriteFile(filepath.Join(home, "gateway.pid"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	since := time.Now()
	run := []string{"python", "-m", "hermes_cli.main", "--profile", "default", "gateway", "run", "--quiet"}
	gateway(run, since)
	if m.stopHermesGateway(home, since) {
		t.Error("stopped the person's own gateway")
	}
	gateway(append(run, "--idle-exit"), since.Add(-time.Hour))
	if m.stopHermesGateway(home, since) {
		t.Error("stopped a gateway older than the session")
	}
	cmd := gateway(append(run, "--idle-exit"), since)
	if !m.stopHermesGateway(home, since) {
		t.Fatal("not stopped")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
}
