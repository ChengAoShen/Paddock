package session

import "testing"

// A thought under a second says no time: Codex's summaries come at once
// and showed "Thinking · 0s".
func TestThoughtHead(t *testing.T) {
	if got := thoughtHead(0.2); got != "Thinking" {
		t.Errorf("0.2 s: %q", got)
	}
	if got := thoughtHead(9); got != "Thinking · 9s" {
		t.Errorf("9 s: %q", got)
	}
}

// A team's role names on a review card are words of the page, not ids: a
// real review read "lead 的审查".
func TestReviewerName(t *testing.T) {
	for in, want := range map[string]string{"lead": "Lead", "Reviewer": "Reviewer", "calc": "calc"} {
		if got := reviewerName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
