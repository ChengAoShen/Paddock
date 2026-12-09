package claudebridge

import (
	"encoding/json"
	"time"
)

// A reply the tap didn't stream is told whole, from the transcript, as
// magpie's helper tells it where Claude Code loads no tap: Claude Code
// 2.1.339 and later is a Bun build that ignores BUN_OPTIONS, so tap.js is
// never loaded and only the transcript says what the model answered.
// Claude Code writes a row for each content block of an assistant message
// once the message has ended, each row with the message's id, its final
// stop_reason and its usage. The rows of one message are told as the
// events -p streams for it: message_start, each block's start, one delta
// and stop, then message_delta and message_stop. The message ends once
// none of its rows came for messageQuiet, or anything else did.

// messageQuiet is how long after a message's last row it is taken as whole
// (magpie's messageQuiet).
var messageQuiet = 150 * time.Millisecond

// wholeMsg is the message being told whole.
type wholeMsg struct {
	id     string
	blocks int
	stop   string
	stopSq any
	usage  map[string]any
	last   time.Time
}

// streamUsageKeys are the usage fields Anthropic's own stream has; Claude Code's
// own (fallback_credit) are left out.
var streamUsageKeys = []string{"input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens",
	"cache_creation", "server_tool_use", "service_tier"}

func pickUsage(u map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range streamUsageKeys {
		if v, ok := u[k]; ok && v != nil {
			out[k] = v
		}
	}
	if _, ok := out["input_tokens"]; !ok {
		out["input_tokens"] = 0
	}
	if _, ok := out["output_tokens"]; !ok {
		out["output_tokens"] = 0
	}
	return out
}

func (p *tuiProc) streamEvent(e map[string]any) {
	p.emit(map[string]any{"type": "stream_event", "event": e, "parent_tool_use_id": nil})
}

// wholeRow tells an assistant row's block, starting its message first when
// the row is a new message's.
func (p *tuiProc) wholeRow(raw json.RawMessage) {
	var m struct {
		ID           string            `json:"id"`
		Model        string            `json:"model"`
		StopReason   string            `json:"stop_reason"`
		StopSequence any               `json:"stop_sequence"`
		Usage        map[string]any    `json:"usage"`
		Content      []json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil || m.ID == "" {
		return
	}
	if p.whole != nil && p.whole.id != m.ID {
		p.endWhole()
	}
	w := p.whole
	if w == nil {
		w = &wholeMsg{id: m.ID}
		p.whole = w
		p.streamEvent(map[string]any{"type": "message_start", "message": map[string]any{"id": m.ID, "type": "message",
			"role": "assistant", "model": m.Model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil,
			"usage": pickUsage(m.Usage)}})
	}
	if m.StopReason != "" {
		w.stop = m.StopReason
	}
	if m.StopSequence != nil {
		w.stopSq = m.StopSequence
	}
	if m.Usage != nil {
		w.usage = m.Usage
	}
	for _, c := range m.Content {
		p.wholeBlock(w.blocks, c)
		w.blocks++
	}
	w.last = time.Now()
}

// wholeBlock tells one content block as its start, one delta and its stop.
func (p *tuiProc) wholeBlock(i int, raw json.RawMessage) {
	var blk map[string]any
	if json.Unmarshal(raw, &blk) != nil {
		return
	}
	start := blk
	var deltas []map[string]any
	switch blk["type"] {
	case "text":
		start = map[string]any{"type": "text", "text": ""}
		if s, _ := blk["text"].(string); s != "" {
			deltas = append(deltas, map[string]any{"type": "text_delta", "text": s})
		}
	case "thinking":
		start = map[string]any{"type": "thinking", "thinking": ""}
		if s, _ := blk["thinking"].(string); s != "" {
			deltas = append(deltas, map[string]any{"type": "thinking_delta", "thinking": s})
		}
		if s, _ := blk["signature"].(string); s != "" {
			deltas = append(deltas, map[string]any{"type": "signature_delta", "signature": s})
		}
	case "tool_use":
		start = map[string]any{"type": "tool_use", "id": blk["id"], "name": blk["name"], "input": map[string]any{}}
		in := blk["input"]
		if in == nil {
			in = map[string]any{}
		}
		deltas = append(deltas, map[string]any{"type": "input_json_delta", "partial_json": string(mustJSON(in))})
	}
	p.streamEvent(map[string]any{"type": "content_block_start", "index": i, "content_block": start})
	for _, d := range deltas {
		p.streamEvent(map[string]any{"type": "content_block_delta", "index": i, "delta": d})
	}
	p.streamEvent(map[string]any{"type": "content_block_stop", "index": i})
}

// endWhole ends the message being told whole, if any.
func (p *tuiProc) endWhole() {
	w := p.whole
	if w == nil {
		return
	}
	p.whole = nil
	stop := w.stop
	if stop == "" {
		stop = "end_turn"
	}
	p.streamEvent(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": w.stopSq},
		"usage": pickUsage(w.usage)})
	p.streamEvent(map[string]any{"type": "message_stop"})
}

// wholeQuiet ends the message being told whole once its rows stopped.
func (p *tuiProc) wholeQuiet() {
	if p.whole != nil && time.Since(p.whole.last) >= messageQuiet {
		p.endWhole()
	}
}
