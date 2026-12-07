package profile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/agentcfg"
)

func sandbox(t *testing.T) agentcfg.Env {
	t.Helper()
	h := t.TempDir()
	return agentcfg.Env{GOOS: "darwin", Home: h, Paddock: filepath.Join(h, ".config", "paddock"),
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("not found") }}
}

const base = "http://127.0.0.1:3535"

// Saving what is wired and switching between profiles wires the agents of
// the one picked and puts back those it leaves out.
func TestSaveAndSwitch(t *testing.T) {
	e := sandbox(t)
	codex := filepath.Join(e.Home, ".codex", "config.toml")
	os.MkdirAll(filepath.Dir(codex), 0o755)
	os.WriteFile(codex, []byte("model = \"gpt-5.5\"\n"), 0o600)

	work := Profile{Agents: map[string]Wiring{"codex": {Model: "group/coding"}, "goose": {Model: "openai/gpt-5.5"}}}
	for _, s := range Apply(e, work, base, "paddock", false) {
		if s.Err != nil {
			t.Fatal(s.Agent, s.Err)
		}
	}
	snap, err := Snapshot(e)
	if err != nil || len(snap.Agents) != 2 || snap.Agents["codex"].Model != "group/coding" {
		t.Fatal(err, snap)
	}
	f, _ := Load(e)
	f.Profiles["work"], f.Active = snap, "work"
	f.Profiles["home"] = Profile{Agents: map[string]Wiring{"goose": {Model: "deepseek/deepseek-v4"}}}
	if err := f.Save(e); err != nil {
		t.Fatal(err)
	}
	f, _ = Load(e)
	if got := f.Names(); len(got) != 2 || got[0] != "home" {
		t.Fatal(got)
	}
	steps := Apply(e, f.Profiles["home"], base, "paddock", false)
	if len(steps) != 2 || steps[1].Action != "restore" || steps[1].Agent != "codex" {
		t.Fatalf("%+v", steps)
	}
	if b, _ := os.ReadFile(codex); string(b) != "model = \"gpt-5.5\"\n" {
		t.Fatalf("codex not put back: %s", b)
	}
	if st := agentcfg.StatusOf(e, agentcfg.Find("goose"), base).State; st.Model != "deepseek/deepseek-v4" || !st.Gateway {
		t.Fatalf("%+v", st)
	}
}
