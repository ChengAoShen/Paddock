package client

import "testing"

// A sign-in subscription is a subscription before its usage windows are
// read: a Claude Team login was shown as "Pay-as-you-go".
func TestCategoryOfSignIns(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "copilot", "antigravity", "gemini-cli", "grok"} {
		if got := categoryOf(kind, kind, GatewayAccount{Plan: "team"}); got != "subscription" {
			t.Errorf("%s: %q, want subscription", kind, got)
		}
	}
	if got := categoryOf("deepseek", "openai-chat", GatewayAccount{}); got != "payg" {
		t.Errorf("a key: %q, want payg", got)
	}
}
