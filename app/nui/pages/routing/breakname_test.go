package routing

import (
	"strings"
	"testing"
)

// A model's name breaks only after a dash or slash, and loses nothing
// when the break marks are taken out (the tip says it whole).
func TestBreakName(t *testing.T) {
	got := breakName("claude-opus-5-5")
	if got != "claude-​opus-​5-​5" || strings.ReplaceAll(got, "​", "") != "claude-opus-5-5" {
		t.Errorf("%q", got)
	}
}
