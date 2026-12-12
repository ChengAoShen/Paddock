package client

import "testing"

func TestAnalyzeContextCache(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		input, cached, fresh int64
		hit                  float64
	}{
		{"partial", 100, 74, 26, 74},
		{"zero input", 0, 40, 0, 0},
		{"overreported cache", 100, 150, 0, 100},
		{"negative cache", 100, -1, 100, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := AnalyzeContext(&SessionDetail{Agent: Agent{TokensIn: tc.input, TokensCached: tc.cached, TokensOut: 12}})
			if got.CacheHitRate != tc.hit || got.FreshInput != tc.fresh || got.TokensOut != 12 || got.TopDriver != "" {
				t.Fatalf("unexpected usage: %+v", got)
			}
		})
	}
	if got := AnalyzeContext(nil); got != (ContextBreakdown{}) {
		t.Fatalf("nil detail produced %+v", got)
	}
}

func TestAnalyzeContextBuckets(t *testing.T) {
	d := &SessionDetail{
		Agent: Agent{ContextUsed: 101, ContextSize: 200},
		Items: []Item{
			{Kind: "user", Text: "你好呀", Files: []string{"notes.txt"}, Images: []Attachment{{URL: "att:hash"}}},
			{Kind: "agent", Text: "abcdef"},
			{Kind: "thought", Text: "abc"},
			{Kind: "tool", Tool: &ToolCall{Input: "abc", Output: "abcdefghi", Diff: "abcdef", Images: []Attachment{{URL: "data:image/png;base64,AQI="}}}},
			{Kind: "notice", Text: "This notice is omitted from the estimate."},
		},
	}
	got := AnalyzeContext(d)
	if got.UserPct != 10 || got.AssistantPct != 20 || got.ToolPct != 60 || got.ThinkingPct != 10 || got.TopDriver != "tools" {
		t.Fatalf("unexpected shares: %+v", got)
	}
	if got.UserTokens+got.AssistantTokens+got.ToolTokens+got.ThinkingTokens != 101 || got.ContextSize != 200 {
		t.Fatalf("unexpected scaled usage: %+v", got)
	}
	if got.ImageCount != 2 || got.FileCount != 1 || got.AttachmentBytes != 2 {
		t.Fatalf("unexpected attachments: %+v", got)
	}
	d.Agent.ContextUsed = 0
	got = AnalyzeContext(d)
	if got.UserTokens != 1 || got.AssistantTokens != 2 || got.ToolTokens != 6 || got.ThinkingTokens != 1 {
		t.Fatalf("unexpected unscaled estimates: %+v", got)
	}
}
