package providers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The effort an agent asks is fitted to the levels the model lists: Claude
// Code's max on a model up to high goes as high, a Chat agent's minimal on
// one from low as low; a model whose levels aren't known gets it as asked.
func TestCodexEffortFitsTheModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models_cache.json")
	cache := `{"models":[{"slug":"gpt-x","supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"}]}]}`
	if err := os.WriteFile(path, []byte(cache), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &codexCache{path: path}
	for _, k := range []struct{ model, asked, want string }{
		{"gpt-x", "max", "high"}, {"gpt-x", "xhigh", "high"}, {"gpt-x", "minimal", "low"},
		{"gpt-x", "medium", "medium"}, {"gpt-y", "max", "max"},
	} {
		out, _, err := codexBody([]byte(`{"model":"m","input":"hi","reasoning":{"effort":"`+k.asked+`"}}`), k.model, c, true, "s")
		if err != nil {
			t.Fatal(err)
		}
		var b struct {
			Reasoning struct {
				Effort string `json:"effort"`
			} `json:"reasoning"`
		}
		_ = json.Unmarshal(out, &b)
		if b.Reasoning.Effort != k.want {
			t.Errorf("%s at %s: sent %q, want %q", k.model, k.asked, b.Reasoning.Effort, k.want)
		}
	}
}
