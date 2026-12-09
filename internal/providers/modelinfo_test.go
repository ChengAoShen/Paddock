package providers

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// What Codex's own model listing (its sign-in's models cache) says of a
// model is what the gateway lists for it.
func TestCodexModelInfo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models_cache.json")
	cache := `{"models":[{"slug":"gpt-6-luna","context_window":272000,"input_modalities":["text","image"],
		"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"}]},{"slug":"gpt-6-mini"}]}`
	if err := os.WriteFile(path, []byte(cache), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &CodexProvider{cache: &codexCache{path: path}}
	in, ok := p.ModelInfo("gpt-6-luna")
	if !ok || in.Window != 272000 || !in.Images || !slices.Equal(in.Efforts, []string{"low", "high"}) {
		t.Errorf("gpt-6-luna: %+v %v", in, ok)
	}
	if in, ok := p.ModelInfo("gpt-6-mini"); !ok || in.Window != 0 || in.Images {
		t.Errorf("gpt-6-mini: %+v %v", in, ok)
	}
	if _, ok := p.ModelInfo("gpt-7"); ok {
		t.Error("a model the listing lacks")
	}
}
