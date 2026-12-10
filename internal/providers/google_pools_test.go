package providers

import (
	"testing"
	"time"

	"paddock/internal/pool"
)

// A Google quota counts for its own models: Antigravity's spent Claude &
// GPT pool keeps Gemini on the account, Gemini CLI's spent pro day keeps
// flash, and a 429 rests the account no longer than the plan says.
func TestGoogleWindowsCountForTheirModels(t *testing.T) {
	var s pool.State
	reset := time.Now().Add(6 * 24 * time.Hour)
	s.SetWindow("Claude & GPT week", pool.Window{Kind: pool.KindWeek, UsedPercent: 100, ResetAt: reset, Model: agyPoolModels("Claude & GPT")})
	s.SetWindow("Gemini 5h", pool.Window{Kind: pool.Kind5h, UsedPercent: 10, ResetAt: time.Now().Add(time.Hour), Model: agyPoolModels("Gemini")})
	s.SetWindow("gemini-2.5-pro", pool.Window{Kind: pool.KindDay, UsedPercent: 100, ResetAt: reset, Model: "gemini-2.5-pro"})
	for model, want := range map[string]bool{"claude-sonnet-4-6": true, "gpt-oss-120b": true, "gemini-3-flash": false, "gemini-2.5-pro": true, "gemini-2.5-flash": false} {
		if spent, _ := s.Spent(model); spent != want {
			t.Errorf("Spent(%s) = %v", model, spent)
		}
	}
	if !s.SpentOnly("claude-sonnet-4-6") {
		t.Error("a pool's spent window is not the whole account's")
	}
	if d := s.Fail(pool.FailQuota, time.Time{}); d > time.Hour {
		t.Errorf("a quota 429 rested the account %v, to another family's reset", d)
	}
}
