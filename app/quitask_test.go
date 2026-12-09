//go:build !ios && !android

package main

import (
	"strings"
	"testing"
)

// The question before quitting says what stops, and nothing is asked
// when nothing would stop (no local services, no Hub hosted here).
func TestQuitText(t *testing.T) {
	t.Setenv("PADDOCK_LANG", "en")
	for _, c := range []struct {
		agents, devices int
		want            string
	}{
		{2, 1, "2 agents on this machine will stop, and 1 connected device will lose the Hub."},
		{3, 0, "3 agents on this machine will stop."},
		{0, 2, "2 connected devices will lose the Hub."},
	} {
		if got := quitText(c.agents, c.devices); !strings.HasPrefix(got, c.want) || !strings.Contains(got, "Keep running in the background") {
			t.Errorf("quitText(%d, %d) = %q", c.agents, c.devices, got)
		}
	}
	t.Setenv("PADDOCK_LANG", "zh")
	if got := quitText(1, 2); !strings.HasPrefix(got, "本机的 1 个 Agent 会停止，已连接的 2 台设备会连不上 Hub。") {
		t.Errorf("zh: %q", got)
	}
	if a, d := quitStops(); a != 0 || d != 0 {
		t.Errorf("nothing hosted here, yet quitting stops %d agents and %d devices", a, d)
	}
}
