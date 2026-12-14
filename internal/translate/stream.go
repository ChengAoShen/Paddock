package translate

import (
	"encoding/json"
	"strings"
)

// The gateway always streams from the upstream. An upstream decoder turns the
// upstream's SSE into Anthropic stream events and hands them to a Sink; the
// sink re-encodes them in the client's format, or an Accumulator collects them
// into one response when the client did not ask for a stream.

// StreamEvent is an Anthropic Messages stream event.
type StreamEvent struct {
	Type         string       `json:"type"`
	Message      *MsgResponse `json:"message,omitempty"`
	Index        int          `json:"index"`
	ContentBlock *Block       `json:"content_block,omitempty"`
	Delta        *Delta       `json:"delta,omitempty"`
	Usage        *Usage       `json:"usage,omitempty"`
	Error        *ErrorBody   `json:"error,omitempty"`
}

// Delta is a content_block_delta or message_delta payload.
type Delta struct {
	Type         string  `json:"type,omitempty"` // text_delta | input_json_delta | thinking_delta | signature_delta
	Text         string  `json:"text,omitempty"`
	PartialJSON  string  `json:"partial_json,omitempty"`
	Thinking     string  `json:"thinking,omitempty"`
	Signature    string  `json:"signature,omitempty"`
	StopReason   string  `json:"stop_reason,omitempty"`
	StopSequence *string `json:"stop_sequence,omitempty"`
}

// ErrorBody is an Anthropic error.
type ErrorBody struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// MarshalJSON drops the index from events that have none.
func (e StreamEvent) MarshalJSON() ([]byte, error) {
	type plain StreamEvent
	switch e.Type {
	case "content_block_start", "content_block_delta", "content_block_stop":
		return json.Marshal(plain(e))
	}
	m := map[string]any{"type": e.Type}
	if e.Message != nil {
		m["message"] = e.Message
	}
	if e.Delta != nil {
		m["delta"] = e.Delta
	}
	if e.Usage != nil {
		m["usage"] = e.Usage
	}
	if e.Error != nil {
		m["error"] = e.Error
	}
	return json.Marshal(m)
}

// Sink receives Anthropic stream events in order.
type Sink interface {
	Event(StreamEvent) error
}

// ---- Anthropic sink: writes the events as they are ----

// AnthropicSink writes Anthropic SSE.
type AnthropicSink struct{ W *SSEWriter }

func (s AnthropicSink) Event(e StreamEvent) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return s.W.Write(e.Type, b)
}

// ---- Accumulator: builds one MsgResponse ----

// Accumulator collects a stream into a MsgResponse.
type Accumulator struct {
	Resp    MsgResponse
	json    map[int]*strings.Builder
	Err     *ErrorBody
	started bool
}

func (a *Accumulator) Event(e StreamEvent) error {
	switch e.Type {
	case "message_start":
		if e.Message != nil {
			a.Resp = *e.Message
			a.Resp.Content = nil
		}
		a.started = true
	case "content_block_start":
		for len(a.Resp.Content) <= e.Index {
			a.Resp.Content = append(a.Resp.Content, Block{})
		}
		if e.ContentBlock != nil {
			a.Resp.Content[e.Index] = *e.ContentBlock
		}
	case "content_block_delta":
		if e.Index >= len(a.Resp.Content) || e.Delta == nil {
			return nil
		}
		b := &a.Resp.Content[e.Index]
		switch e.Delta.Type {
		case "text_delta":
			b.Text += e.Delta.Text
		case "thinking_delta":
			b.Thinking += e.Delta.Thinking
		case "signature_delta":
			b.Signature += e.Delta.Signature
		case "input_json_delta":
			if a.json == nil {
				a.json = map[int]*strings.Builder{}
			}
			if a.json[e.Index] == nil {
				a.json[e.Index] = &strings.Builder{}
			}
			a.json[e.Index].WriteString(e.Delta.PartialJSON)
		}
	case "content_block_stop":
		if sb := a.json[e.Index]; sb != nil && e.Index < len(a.Resp.Content) {
			raw := sb.String()
			if raw == "" {
				raw = "{}"
			}
			a.Resp.Content[e.Index].Input = json.RawMessage(raw)
		}
	case "message_delta":
		if e.Delta != nil {
			if e.Delta.StopReason != "" {
				a.Resp.StopReason = e.Delta.StopReason
			}
			a.Resp.StopSequence = e.Delta.StopSequence
		}
		if e.Usage != nil {
			mergeUsage(&a.Resp.Usage, *e.Usage)
		}
	case "error":
		a.Err = e.Error
	}
	return nil
}

// Done reports whether a message_start was seen.
func (a *Accumulator) Started() bool { return a.started }

func mergeUsage(dst *Usage, src Usage) {
	if src.InputTokens > 0 {
		dst.InputTokens = src.InputTokens
	}
	if src.OutputTokens > 0 {
		dst.OutputTokens = src.OutputTokens
	}
	if src.CacheCreationInputTokens > 0 {
		dst.CacheCreationInputTokens = src.CacheCreationInputTokens
	}
	if src.CacheReadInputTokens > 0 {
		dst.CacheReadInputTokens = src.CacheReadInputTokens
	}
	if src.CacheCreation != nil {
		dst.CacheCreation = src.CacheCreation
	}
}

// MergeUsage merges src into dst, each count the last non-zero one.
func MergeUsage(dst *Usage, src Usage) { mergeUsage(dst, src) }

// ---- Emitter: helps decoders produce well-formed Anthropic streams ----

// Emitter tracks open blocks so decoders of other formats can produce a valid
// Anthropic event sequence: one block open at a time, indices in order.
type Emitter struct {
	Sink    Sink
	Usage   Usage
	next    int
	open    int // index of the open block, -1 if none
	kind    string
	toolKey string // upstream key of the open tool block
	started bool
	stopped bool
}

// NewEmitter returns an emitter writing to s.
func NewEmitter(s Sink) *Emitter { return &Emitter{Sink: s, open: -1} }

// Start sends message_start once.
func (e *Emitter) Start(id, model string) error {
	if e.started {
		return nil
	}
	e.started = true
	return e.Sink.Event(StreamEvent{Type: "message_start", Message: &MsgResponse{
		ID: id, Type: "message", Role: "assistant", Model: model, Content: []Block{}, Usage: e.Usage,
	}})
}

func (e *Emitter) closeOpen() error {
	if e.open < 0 {
		return nil
	}
	idx := e.open
	e.open, e.kind, e.toolKey = -1, "", ""
	return e.Sink.Event(StreamEvent{Type: "content_block_stop", Index: idx})
}

func (e *Emitter) openBlock(kind string, b Block) error {
	if err := e.closeOpen(); err != nil {
		return err
	}
	e.open, e.kind = e.next, kind
	e.next++
	return e.Sink.Event(StreamEvent{Type: "content_block_start", Index: e.open, ContentBlock: &b})
}

// Text appends text, opening a text block if needed.
func (e *Emitter) Text(s string) error {
	if s == "" {
		return nil
	}
	if e.kind != "text" {
		if err := e.openBlock("text", Block{Type: "text", Text: ""}); err != nil {
			return err
		}
	}
	return e.Sink.Event(StreamEvent{Type: "content_block_delta", Index: e.open, Delta: &Delta{Type: "text_delta", Text: s}})
}

// Thinking appends reasoning text, opening a thinking block if needed.
func (e *Emitter) Thinking(s string) error {
	if s == "" {
		return nil
	}
	if e.kind != "thinking" {
		if err := e.openBlock("thinking", Block{Type: "thinking", Thinking: ""}); err != nil {
			return err
		}
	}
	return e.Sink.Event(StreamEvent{Type: "content_block_delta", Index: e.open, Delta: &Delta{Type: "thinking_delta", Thinking: s}})
}

// Signature attaches a signature to the open thinking block.
func (e *Emitter) Signature(s string) error {
	if s == "" || e.kind != "thinking" {
		return nil
	}
	return e.Sink.Event(StreamEvent{Type: "content_block_delta", Index: e.open, Delta: &Delta{Type: "signature_delta", Signature: s}})
}

// ToolStart opens a tool_use block. key identifies the call upstream.
func (e *Emitter) ToolStart(key, id, name string) error {
	if err := e.openBlock("tool", Block{Type: "tool_use", ID: id, Name: name, Input: json.RawMessage("{}")}); err != nil {
		return err
	}
	e.toolKey = key
	return nil
}

// ToolArgs appends argument JSON to the open tool block.
func (e *Emitter) ToolArgs(s string) error {
	if s == "" || e.kind != "tool" {
		return nil
	}
	return e.Sink.Event(StreamEvent{Type: "content_block_delta", Index: e.open, Delta: &Delta{Type: "input_json_delta", PartialJSON: s}})
}

// OpenToolKey is the upstream key of the open tool block, "" if none.
func (e *Emitter) OpenToolKey() string {
	if e.kind == "tool" {
		return e.toolKey
	}
	return ""
}

// CloseBlock closes whatever block is open.
func (e *Emitter) CloseBlock() error { return e.closeOpen() }

// Stop closes the open block and ends the message.
func (e *Emitter) Stop(reason string) error {
	if e.stopped {
		return nil
	}
	e.stopped = true
	if err := e.closeOpen(); err != nil {
		return err
	}
	u := e.Usage
	if err := e.Sink.Event(StreamEvent{Type: "message_delta", Delta: &Delta{StopReason: reason}, Usage: &u}); err != nil {
		return err
	}
	return e.Sink.Event(StreamEvent{Type: "message_stop"})
}

// Stopped reports whether Stop was called.
func (e *Emitter) Stopped() bool { return e.stopped }

// Started reports whether Start was called.
func (e *Emitter) Started() bool { return e.started }
