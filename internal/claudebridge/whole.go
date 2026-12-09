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
// stop_reason and its usage. The rows of one message are kept until it is
// whole, then told as the events -p streams for it: message_start, each
// block's start, one delta and stop, then message_delta and message_stop.
// The message is whole once none of its rows came for messageQuiet, or
// anything else did.
//
// A message that calls the agent's tools may not be written until its
// calls are answered: Claude Code starts a call as soon as the model has
// streamed it (before the message ends) and writes the message only once
// the call returns (2.1.340; magpie #9441). The result is the agent's to
// give, so it would wait for ever. A call the transcript hasn't shown
// within callFirst of reaching Paddock's MCP server tells itself, as
// magpie's onCall does: a message calling it (with any other call that
// came meanwhile) is the reply, and the message Claude Code writes later
// holding it is left out, its usage told with the next message.

// messageQuiet is how long after a message's last row it is taken as whole
// (magpie's messageQuiet).
var messageQuiet = 150 * time.Millisecond

// callFirst is how long a call of the agent's tool waits for its message in
// the transcript before it tells itself (magpie's callFirst: a message
// written before its call was read 118 to 162ms after the call came in).
var callFirst = 500 * time.Millisecond

// wholeMsg is the message being read whole.
type wholeMsg struct {
	id     string
	model  string
	blocks []json.RawMessage
	uses   []string // its tool calls' ids
	stop   string
	stopSq any
	usage  map[string]any
	last   time.Time
}

// heldCall is a call of the agent's tool, as Claude Code made it over MCP.
type heldCall struct {
	id   string // Claude Code's tool_use id (_meta "claudecode/toolUseId")
	name string // as the run offers it
	args json.RawMessage
	at   time.Time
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

// wholeRow keeps an assistant row's blocks, ending the message before when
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
		w = &wholeMsg{id: m.ID, model: m.Model}
		p.whole = w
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
		var b struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(c, &b) == nil && b.Type == "tool_use" && b.ID != "" {
			w.uses = append(w.uses, b.ID)
			p.seenUse[b.ID] = true
		}
		w.blocks = append(w.blocks, c)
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

// endWhole tells the message being read whole, if any: all of it, or
// nothing when its calls told themselves (tellCalls) already.
func (p *tuiProc) endWhole() {
	w := p.whole
	if w == nil {
		return
	}
	p.whole = nil
	late := false
	for _, id := range w.uses {
		if p.told[id] {
			late = true
			delete(p.told, id)
		}
	}
	if late {
		// the client has its calls; what it cost goes with the next message
		addUsage(p.owed, w.usage)
		return
	}
	usage := w.usage
	if len(p.owed) > 0 {
		usage = summed(p.owed, w.usage, 0)
		p.owed = map[string]float64{}
	}
	stop := w.stop
	if stop == "" {
		stop = "end_turn"
	}
	p.streamEvent(map[string]any{"type": "message_start", "message": map[string]any{"id": w.id, "type": "message",
		"role": "assistant", "model": w.model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": pickUsage(usage)}})
	for i, b := range w.blocks {
		p.wholeBlock(i, b)
	}
	p.streamEvent(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": w.stopSq},
		"usage": pickUsage(usage)})
	p.streamEvent(map[string]any{"type": "message_stop"})
}

// wholeQuiet ends the message being read whole once its rows stopped.
func (p *tuiProc) wholeQuiet() {
	if p.whole != nil && time.Since(p.whole.last) >= messageQuiet {
		p.endWhole()
	}
}

// called hands tail a call of the agent's tool Claude Code made, when
// replies are told whole: tail tells it if its message doesn't come.
func (p *tuiProc) called(id, name string, args json.RawMessage) {
	if p.streaming || id == "" {
		return
	}
	select {
	case p.calls <- heldCall{id: id, name: name, args: args, at: time.Now()}:
	default:
	}
}

// tellCalls tells the calls whose message the transcript hasn't shown
// within callFirst as a message of their own, calling them all.
func (p *tuiProc) tellCalls() {
	if len(p.held) == 0 || time.Since(p.held[0].at) < callFirst {
		return
	}
	var tell []heldCall
	for _, c := range p.held {
		if !p.seenUse[c.id] {
			tell = append(tell, c)
		}
	}
	p.held = nil
	if len(tell) == 0 {
		return
	}
	p.endWhole()
	p.streamEvent(map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_" + randomToken()[:24], "type": "message",
		"role": "assistant", "model": p.model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": pickUsage(nil)}})
	for i, c := range tell {
		p.told[c.id] = true
		args := c.args
		if len(args) == 0 || string(args) == "null" {
			args = json.RawMessage("{}")
		}
		p.wholeBlock(i, mustJSON(map[string]any{"type": "tool_use", "id": c.id, "name": mcpPrefix + c.name, "input": args}))
	}
	p.streamEvent(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use", "stop_sequence": nil},
		"usage": pickUsage(nil)})
	p.streamEvent(map[string]any{"type": "message_stop"})
}
