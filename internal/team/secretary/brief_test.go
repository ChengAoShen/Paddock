package secretary

import (
	"strings"
	"testing"
)

// The Secretary's brief names its bus tools the way Claude Code does
// (mcp__paddock__<tool>), or the agent calls the bare name and fails.
func TestSecretaryBriefSaysHowToolsAreNamed(t *testing.T) {
	if p := secretaryBrief(SecretarySettings{}); !strings.Contains(p, "mcp__paddock__<tool>") {
		t.Errorf("the Secretary's brief does not say how the tools are named:\n%s", p)
	}
}
