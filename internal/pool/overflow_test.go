package pool

import "testing"

func TestTooLong(t *testing.T) {
	for msg, want := range map[string]bool{
		"context_length_exceeded: Your input exceeds the context window of this model.": true,
		"prompt is too long: 220000 tokens > 200000 maximum":                            true,
		"This model's maximum context length is 128000 tokens.":                         true,
		"Prompt 超长":   true, // z.ai 1261
		"输入长度超过上下文限制": true,
		"max_tokens: 64000 > 32000, which is the maximum allowed number of output tokens":          false,
		"Too many tokens, please wait before trying again.":                                        false,
		"rate limit: too many input tokens per minute":                                             false,
		"usage_limit_reached: The usage limit has been reached":                                    false,
		"invalid_request_error: messages.1.content.0: unexpected tool_use_id found in tool_result": false,
	} {
		if got := TooLong(msg); got != want {
			t.Errorf("TooLong(%q) = %v, want %v", msg, got, want)
		}
	}
}
