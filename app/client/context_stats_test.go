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
	// A cache write is not fresh input: it is priced apart, and shown so.
	got := AnalyzeContext(&SessionDetail{Agent: Agent{TokensIn: 100, TokensCached: 60, TokensCacheWrite: 30, TokensOut: 5}})
	if got.CacheHitRate != 60 || got.FreshInput != 10 || got.TokensCacheWrite != 30 {
		t.Fatalf("with cache writes: %+v", got)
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

func TestSplitTokens(t *testing.T) {
	for _, tc := range []struct {
		in, read, write int64
		want            TokenSplit
	}{
		{1000, 900, 50, TokenSplit{In: 1000, Read: 900, Write: 50, Fresh: 50, Hit: 90}},
		{100, 150, 10, TokenSplit{In: 100, Read: 100, Write: 0, Fresh: 0, Hit: 100}},
		{100, 80, 50, TokenSplit{In: 100, Read: 80, Write: 20, Fresh: 0, Hit: 80}},
		{0, 0, 0, TokenSplit{}},
	} {
		if got := SplitTokens(tc.in, tc.read, tc.write, 0); got != tc.want {
			t.Errorf("SplitTokens(%d, %d, %d) = %+v, want %+v", tc.in, tc.read, tc.write, got, tc.want)
		}
	}
}
