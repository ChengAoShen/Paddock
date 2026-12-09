package nui

import (
	"strings"
	"testing"
)

// The Chinese says Agent, not 智能体 (the pool's confirmation of copying a
// sign-in to the Hub said 智能体).
func TestZhSaysAgent(t *testing.T) {
	for _, m := range []map[string]string{zhStrings, zhNative, agentdExact} {
		for k, v := range m {
			if strings.Contains(v, "智能体") {
				t.Errorf("%q → %q", k, v)
			}
		}
	}
}
