package translate

import (
	"encoding/json"
	"io"
)

// DecodeAnthropicStream reads an Anthropic SSE body and forwards its events.
func DecodeAnthropicStream(body io.Reader, sink Sink) error {
	r := NewSSEReader(body)
	for {
		ev, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var se StreamEvent
		if err := json.Unmarshal(ev.Data, &se); err != nil || se.Type == "" || se.Type == "ping" {
			continue
		}
		if se.Type == "error" && se.Error != nil {
			return &UpstreamError{Code: se.Error.Type, Message: se.Error.Message}
		}
		if err := sink.Event(se); err != nil {
			return err
		}
	}
}

// PeekUsage reads token usage out of one raw SSE event of format f, for
// streams relayed without translation. ok is false when the event has none.
func PeekUsage(format string, data []byte) (u Usage, ok bool) {
	switch format {
	case "anthropic":
		var se StreamEvent
		if json.Unmarshal(data, &se) != nil {
			return u, false
		}
		if se.Type == "message_start" && se.Message != nil {
			return se.Message.Usage, true
		}
		if se.Type == "message_delta" && se.Usage != nil {
			return *se.Usage, true
		}
	case "responses":
		var re respEvent
		if json.Unmarshal(data, &re) != nil || re.Response == nil || re.Response.Usage == nil {
			return u, false
		}
		ru := re.Response.Usage
		u.InputTokens, u.OutputTokens = ru.InputTokens, ru.OutputTokens
		if d := ru.InputTokensDetails; d != nil {
			u.CacheReadInputTokens = d.CachedTokens
			u.InputTokens -= d.CachedTokens
		}
		return u, true
	case "chat":
		var ch ChatChunk
		if json.Unmarshal(data, &ch) != nil || ch.Usage == nil {
			return u, false
		}
		u.InputTokens, u.OutputTokens = ch.Usage.PromptTokens, ch.Usage.CompletionTokens
		if d := ch.Usage.PromptTokensDetails; d != nil {
			u.CacheReadInputTokens = d.CachedTokens
			u.InputTokens -= d.CachedTokens
		}
		return u, true
	}
	return u, false
}

// IsPreamble reports whether a raw event of format f carries no content yet,
// so a stream that fails after it can still move to another account.
func IsPreamble(format, event string, data []byte) bool {
	var t struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(data, &t)
	typ := t.Type
	if typ == "" {
		typ = event
	}
	switch format {
	case "anthropic":
		return typ == "message_start" || typ == "ping"
	case "responses":
		return typ == "response.created" || typ == "response.in_progress" || typ == "codex.rate_limits"
	case "chat":
		var ch ChatChunk
		if json.Unmarshal(data, &ch) != nil {
			return false
		}
		for _, c := range ch.Choices {
			if d := c.Delta; d != nil && (d.ReasoningContent != "" || len(d.ToolCalls) > 0 || (d.Content != nil && d.Content != "")) {
				return false
			}
		}
		return true
	}
	return false
}

// IsStreamError reports whether a raw event is an error event, and its text.
func IsStreamError(format, event string, data []byte) (string, bool) {
	var t struct {
		Type  string `json:"type"`
		Error *struct {
			Type    string `json:"type"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Response *struct {
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"response"`
	}
	_ = json.Unmarshal(data, &t)
	typ := t.Type
	if typ == "" {
		typ = event
	}
	switch {
	case typ == "error" || (format == "chat" && t.Error != nil):
		if t.Error != nil {
			return t.Error.Code + t.Error.Type + ": " + t.Error.Message, true
		}
		return string(data), true
	case typ == "response.failed":
		if t.Response != nil && t.Response.Error != nil {
			return t.Response.Error.Code + ": " + t.Response.Error.Message, true
		}
		return string(data), true
	}
	return "", false
}
