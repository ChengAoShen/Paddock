package agentd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
)

// A program that reaches the pool only through its own config (OpenCode
// here, a fake behind its id) does not start through the pool unwired:
// it would run on its own provider (OpenCode's hosted free model) with
// nobody having chosen it. Made direct on purpose, or once wired, it
// starts; unwired again, it is not resumed through the pool.
func TestUnwiredProgramRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	m := newManager(t)
	env := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	m.reg.Add(Agent{ID: "opencode", Name: "OpenCode", Command: acptest.Command(), Args: acptest.Args(), Env: env})
	ctx := context.Background()
	dir := t.TempDir()

	_, err := m.Create(ctx, CreateRequest{Agent: "opencode", Dir: dir})
	if err == nil || err.Error() != "OpenCode is not wired to the quota pool yet: wire it on the Agent programs page, or choose its own sign-in" {
		t.Fatalf("unwired through the pool: %v", err)
	}
	if list, _ := m.Sessions(); len(list) != 0 {
		t.Fatalf("a session was made: %+v", list)
	}
	if _, err := m.Create(ctx, CreateRequest{Agent: "opencode", Dir: dir, Pool: true}); err == nil {
		t.Fatal("asked for the pool, unwired: started")
	}

	direct, err := m.Create(ctx, CreateRequest{Agent: "opencode", Dir: dir, Direct: true})
	if err != nil || direct.Gateway {
		t.Fatalf("direct on purpose: %+v %v", direct, err)
	}

	cfg := filepath.Join(home, ".config", "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(`{"model": "paddock/fake-1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pooled, err := m.Create(ctx, CreateRequest{Agent: "opencode", Dir: dir})
	if err != nil || !pooled.Gateway {
		t.Fatalf("wired: %+v %v", pooled, err)
	}
	waitStatus(t, m, pooled.ID, StatusIdle)
	if err := m.Stop(ctx, pooled.ID); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(cfg, []byte(`{"model": "opencode/big-pickle"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Resume(ctx, pooled.ID); err == nil || !strings.Contains(err.Error(), "not wired to the quota pool") {
		t.Fatalf("resumed through the pool, unwired: %v", err)
	}
	if _, err := m.Resume(ctx, direct.ID); err != nil {
		t.Fatalf("the direct session: %v", err)
	}
}
