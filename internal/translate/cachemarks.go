package translate

import "encoding/json"

// Anthropic caches a prompt only up to a block marked for it, which a
// request from another API (Codex's, a Chat client's) never has. Such a
// request, translated for an Anthropic-wire upstream, is marked at the end
// of its system prompt (or, with none, its last tool loaded from the
// start) and at the last block of its last message, so the next turn,
// which only adds to it, reads the conversation so far from the cache
// (magpie's anthropic.go). Two marks, within Anthropic's four.

// Cache marks: Anthropic's default five minutes, and an hour.
var (
	CacheMark5m = json.RawMessage(`{"type":"ephemeral"}`)
	CacheMark1h = json.RawMessage(`{"type":"ephemeral","ttl":"1h"}`)
)

// Marked says the request carries a cache mark of the client's own.
func (m *MsgRequest) Marked() bool {
	for _, b := range m.System {
		if len(b.CacheControl) > 0 {
			return true
		}
	}
	for _, t := range m.Tools {
		if len(t.CacheControl) > 0 {
			return true
		}
	}
	for _, msg := range m.Messages {
		for _, b := range msg.Content {
			if len(b.CacheControl) > 0 {
				return true
			}
		}
	}
	return false
}

// MarkCache puts mark at the system prompt's end, or the last tool not
// deferred when there is no system prompt, and at the last block of the
// last message that may carry one (not thinking, not empty text). A
// request with marks of its own is left as it is. What it changes is
// copied first: the hub's request is shared by every attempt.
func (m *MsgRequest) MarkCache(mark json.RawMessage) {
	if m.Marked() {
		return
	}
	if n := len(m.System); n > 0 {
		m.System = append(SystemPrompt(nil), m.System...)
		for i := n - 1; i >= 0; i-- {
			if markable(m.System[i]) {
				m.System[i].CacheControl = mark
				break
			}
		}
	} else {
		for i := len(m.Tools) - 1; i >= 0; i-- {
			if !m.Tools[i].DeferLoading && m.Tools[i].Type == "" {
				m.Tools = append([]Tool(nil), m.Tools...)
				m.Tools[i].CacheControl = mark
				break
			}
		}
	}
	if n := len(m.Messages); n > 0 {
		last := m.Messages[n-1]
		for i := len(last.Content) - 1; i >= 0; i-- {
			if markable(last.Content[i]) {
				last.Content = append(Content(nil), last.Content...)
				last.Content[i].CacheControl = mark
				m.Messages = append([]Message(nil), m.Messages...)
				m.Messages[n-1] = last
				break
			}
		}
	}
}

// markable says Anthropic takes a cache mark on b: not on thinking, nor on
// an empty text block.
func markable(b Block) bool {
	switch b.Type {
	case "thinking", "redacted_thinking":
		return false
	case "text":
		return b.Text != ""
	}
	return true
}
