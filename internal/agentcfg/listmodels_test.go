package agentcfg

import (
	"slices"
	"testing"
)

func TestParseModelList(t *testing.T) {
	out := "MODEL\n-----\nAuto (auto)\n\x1b[1mQwen3 Coder (qwen3-coder)\x1b[0m\nkimi-k2\nPick one:\nlong name cut…\nGLM 4.6 (glm-4.6)\nkimi-k2\nsee (-flag)\n"
	got, def := ParseModelList(out)
	want := []ListedModel{{"auto", "Auto"}, {"qwen3-coder", "Qwen3 Coder"}, {"kimi-k2", "kimi-k2"}, {"glm-4.6", "GLM 4.6"}}
	if !slices.Equal(got, want) || def != "auto" {
		t.Errorf("got %v default %q", got, def)
	}
}
