package agentcfg

import (
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/modelinfo"
)

// A program whose config holds a list of models is given every model of
// the pool beside the wired one, so its own picker offers them and a
// conversation switches among them in place.
func TestWirePoolList(t *testing.T) {
	pool := []modelinfo.Listed{
		{ID: "fake/a", Window: 1000},
		{ID: "fake/b", Window: 2000, Efforts: []string{"low", "high"}},
		{ID: "group/auto"},
		{ID: "plain"}, // not a pool ref: left out
	}
	tg := Target{Model: "fake/a", Base: base, Key: "paddock", Gateway: true, Pool: pool}
	for id, file := range map[string]string{
		"opencode": ".config/opencode/opencode.json",
		"qwen":     ".qwen/settings.json",
		"kimi":     ".kimi-code/config.toml",
		"copilot":  ".copilot/providers.json",
		"goose":    ".config/goose/custom_providers/paddock.json",
		"pi":       ".pi/agent/models.json",
		"hermes":   ".hermes/config.yaml",
	} {
		t.Run(id, func(t *testing.T) {
			e := sandbox(t)
			a := Find(id)
			if _, err := Use(e, a, tg, false); err != nil {
				t.Fatal(err)
			}
			got := readFile(t, filepath.Join(e.Home, file))
			for _, want := range []string{"fake/a", "fake/b", "group/auto"} {
				if !strings.Contains(got, want) {
					t.Errorf("%s missing:\n%s", want, got)
				}
			}
			if strings.Contains(got, `"plain"`) {
				t.Errorf("a model outside the pool:\n%s", got)
			}
			if st := a.state(e, base); st.Model != "fake/a" || !st.Gateway {
				t.Errorf("state %+v", st)
			}
		})
	}
	// Kimi: a model with efforts declares its off effort too.
	e := sandbox(t)
	if _, err := Use(e, Find("kimi"), tg, false); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(e.Home, ".kimi-code", "config.toml")); strings.Count(got, `off_effort = "none"`) != 1 {
		t.Errorf("kimi off effort:\n%s", got)
	}
}
