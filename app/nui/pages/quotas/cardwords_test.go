package quotas

import (
	"strings"
	"testing"
)

// A card's lines name the plan and the requests, never the provider's
// id ("zhipu-coding · …"); the header's money is what the requests come
// to at API prices (it said "Pay-as-you-go" of subscriptions too).
func TestCardWords(t *testing.T) {
	_, tt := accountApp(t, "/quotas")
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "zhipu-coding ·") || strings.HasPrefix(s, "minimax ·") || strings.HasPrefix(s, "codex ·") {
			t.Errorf("a provider's id on a card: %q", s)
		}
	}
	if !tt.HasText("412 requests today") || !tt.HasText("At API prices") {
		t.Errorf("card or header words: %q", tt.Texts())
	}
}
