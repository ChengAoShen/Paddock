package agentd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"paddock/internal/agentcfg"
)

// Hermes Agent's ACP server runs its sessions in a Hermes gateway, which
// it starts when none is running (hermes_cli/gateway_client.py,
// ensure_gateway_runtime: `hermes_cli.main gateway run --quiet
// --idle-exit`, on macOS as a launchd job, so its parent is pid 1). That
// gateway outlives the session and ends itself only after ten idle
// minutes (gateway.unmanaged_idle_exit_seconds). Seen with Hermes Agent
// 2026.9.24.

// hermesGateway is the gateway record of a Hermes home (gateway.pid).
type hermesGateway struct {
	PID       int      `json:"pid"`
	Argv      []string `json:"argv"`
	StartTime float64  `json:"start_time"`
}

// stopHermesGateway ends the gateway a Hermes session made start: one
// started by a client (--idle-exit: never the person's own `hermes
// gateway run` or service), after since, while no other Hermes session
// of this Hub runs. SIGTERM is what `hermes gateway stop` sends.
func (m *Manager) stopHermesGateway(home string, since time.Time) bool {
	m.mu.Lock()
	for _, s := range m.live {
		if s.agent.ID == "hermes" {
			m.mu.Unlock()
			return false // it may be using the same gateway
		}
	}
	m.mu.Unlock()
	b, err := os.ReadFile(filepath.Join(home, "gateway.pid"))
	if err != nil {
		return false
	}
	var g hermesGateway
	if json.Unmarshal(b, &g) != nil || g.PID <= 1 || !slices.Contains(g.Argv, "--idle-exit") {
		return false
	}
	if g.StartTime > 0 && time.Unix(int64(g.StartTime), 0).Before(since.Add(-2*time.Second)) {
		return false // it was there before the session
	}
	p, err := os.FindProcess(g.PID)
	if err != nil || p.Signal(syscall.Signal(0)) != nil {
		return false
	}
	m.log.Info("stopping the Hermes gateway its session started", "pid", g.PID)
	return p.Signal(syscall.SIGTERM) == nil
}

// hermesHome is the Hermes home its sessions use.
func hermesHome(env map[string]string) string {
	if h := env["HERMES_HOME"]; h != "" {
		return h
	}
	a := agentcfg.Find("hermes")
	return filepath.Dir(a.Files(agentcfg.System()).Config)
}
