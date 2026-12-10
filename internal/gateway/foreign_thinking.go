package gateway

import (
	"strings"

	"paddock/internal/translate"
)

// Thinking another vendor did, or none signed it (a Chat upstream's
// reasoning_content, a Responses upstream's encrypted reasoning Paddock
// carries in a signature), goes to Claude as nothing: sent, Anthropic
// refuses the whole request, "Invalid signature in thinking block" — a
// conversation moved from GPT or DeepSeek to Claude, or Codex on a Claude
// model, failed on its next turn (magpie a6a99717, f3335dd1). What was
// said and called stays. A tool loop whose last assistant turn is left
// with no thinking before its call goes on without thinking, which
// Anthropic otherwise refuses ("Expected thinking … but found tool_use").

// isClaude says model is Claude, whose thinking Anthropic signs. Another
// model on the Messages API (DeepSeek's, Kimi's) may take thinking with no
// signature, and want it back.
func isClaude(model string) bool {
	return strings.Contains(strings.ToLower(model), "claude")
}

// withoutForeignThinking takes such thinking out of a hub request bound
// for Anthropic (a copy's messages; the agent's own stay as they were).
func withoutForeignThinking(m *translate.MsgRequest) {
	changed := false
	var msgs []translate.Message
	for _, msg := range m.Messages {
		if msg.Role != "assistant" {
			msgs = append(msgs, msg)
			continue
		}
		var kept translate.Content
		for _, b := range msg.Content {
			if b.Type == "thinking" && translate.NotAnthropicSigned(b.Signature) {
				changed = true
				continue
			}
			kept = append(kept, b)
		}
		if len(kept) == 0 {
			continue
		}
		msg.Content = kept
		msgs = append(msgs, msg)
	}
	if !changed {
		return
	}
	m.Messages = msgs
	if t := m.Thinking; t != nil && t.Type != "disabled" && lastCallUnthought(m.Messages) {
		m.Thinking = nil
	}
}

func lastCallUnthought(msgs []translate.Message) bool {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "assistant" {
			continue
		}
		c := msgs[i].Content
		hasCall := false
		for _, b := range c {
			hasCall = hasCall || b.Type == "tool_use"
		}
		return hasCall && len(c) > 0 && c[0].Type != "thinking" && c[0].Type != "redacted_thinking"
	}
	return false
}

// withoutForeignThinkingRaw is withoutForeignThinking on an Anthropic
// agent's own body, relayed as it came but for this.
func withoutForeignThinkingRaw(m map[string]any) {
	msgs, _ := m["messages"].([]any)
	changed := false
	var out []any
	lastUnthought := false
	for _, x := range msgs {
		msg, _ := x.(map[string]any)
		blocks, isList := msg["content"].([]any)
		if msg["role"] != "assistant" || !isList {
			out = append(out, x)
			continue
		}
		var kept []any
		for _, bx := range blocks {
			b, _ := bx.(map[string]any)
			if sig, _ := b["signature"].(string); b["type"] == "thinking" && translate.NotAnthropicSigned(sig) {
				changed = true
				continue
			}
			kept = append(kept, bx)
		}
		if len(kept) == 0 {
			continue
		}
		msg["content"] = kept
		out = append(out, msg)
		first, _ := kept[0].(map[string]any)
		hasCall := false
		for _, bx := range kept {
			b, _ := bx.(map[string]any)
			hasCall = hasCall || b["type"] == "tool_use"
		}
		lastUnthought = hasCall && first["type"] != "thinking" && first["type"] != "redacted_thinking"
	}
	if !changed {
		return
	}
	m["messages"] = out
	if th, _ := m["thinking"].(map[string]any); th != nil && th["type"] != "disabled" && lastUnthought {
		delete(m, "thinking")
	}
}
