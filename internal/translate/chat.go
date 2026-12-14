package translate

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// ---- OpenAI Chat Completions wire types ----

// ChatRequest is a /v1/chat/completions request.
type ChatRequest struct {
	Model               string          `json:"model"`
	Messages            []ChatMessage   `json:"messages"`
	MaxTokens           int             `json:"max_tokens,omitempty"`
	MaxCompletionTokens int             `json:"max_completion_tokens,omitempty"`
	Stream              bool            `json:"stream,omitempty"`
	StreamOptions       *StreamOptions  `json:"stream_options,omitempty"`
	Temperature         *float64        `json:"temperature,omitempty"`
	TopP                *float64        `json:"top_p,omitempty"`
	Stop                json.RawMessage `json:"stop,omitempty"`
	Tools               []ChatTool      `json:"tools,omitempty"`
	ToolChoice          json.RawMessage `json:"tool_choice,omitempty"`
	ReasoningEffort     string          `json:"reasoning_effort,omitempty"`
	// PromptCacheKey routes a conversation to where its prompt is cached
	// (OpenAI's, Mistral's)
	PromptCacheKey string `json:"prompt_cache_key,omitempty"`
}

// StreamOptions asks for usage in the last chunk.
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// ChatMessage is one chat message. Content is a string or a list of parts.
type ChatMessage struct {
	Role             string         `json:"role"`
	Content          any            `json:"content"`
	Name             string         `json:"name,omitempty"`
	ToolCalls        []ChatToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string         `json:"tool_call_id,omitempty"`
	ReasoningContent string         `json:"reasoning_content,omitempty"`
}

// ChatPart is a content part.
type ChatPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

// ImageURL is an image part's URL, possibly a data: URL.
type ImageURL struct {
	URL string `json:"url"`
}

// ChatToolCall is a function call by the assistant.
type ChatToolCall struct {
	Index    *int         `json:"index,omitempty"`
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Function ChatFunction `json:"function"`
}

// ChatFunction is a call's name and JSON arguments.
type ChatFunction struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}

// ChatTool is a function tool definition.
type ChatTool struct {
	Type     string      `json:"type"`
	Function ChatToolDef `json:"function"`
}

// ChatToolDef describes a function.
type ChatToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// ChatUsage counts tokens.
type ChatUsage struct {
	PromptTokens        int                `json:"prompt_tokens"`
	CompletionTokens    int                `json:"completion_tokens"`
	TotalTokens         int                `json:"total_tokens"`
	PromptTokensDetails *ChatPromptDetails `json:"prompt_tokens_details,omitempty"`
	// what vendors call the cache read outside the details: DeepSeek's
	// prompt_cache_hit_tokens, a top-level cached_tokens, Fireworks'
	// num_cached_tokens, and a relay's Anthropic names (usage.go)
	PromptCacheHitTokens     int `json:"prompt_cache_hit_tokens,omitempty"`
	CachedTokens             int `json:"cached_tokens,omitempty"`
	NumCachedTokens          int `json:"num_cached_tokens,omitempty"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens,omitempty"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
}

// ChatPromptDetails is what of the prompt was read from the cache and
// written to it.
type ChatPromptDetails struct {
	CachedTokens     int `json:"cached_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// ChatChunk is one streamed chunk, or (with Message set) a whole response.
type ChatChunk struct {
	ID      string       `json:"id"`
	Object  string       `json:"object"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []ChatChoice `json:"choices"`
	Usage   *ChatUsage   `json:"usage,omitempty"`
}

// ChatChoice carries a delta (stream) or a message (whole response).
type ChatChoice struct {
	Index        int          `json:"index"`
	Delta        *ChatMessage `json:"delta,omitempty"`
	Message      *ChatMessage `json:"message,omitempty"`
	FinishReason *string      `json:"finish_reason"`
}

// ---- Chat request -> Anthropic request (inbound) ----

// ChatToMessages converts a client's chat request to the hub format.
func ChatToMessages(c ChatRequest) (MsgRequest, error) {
	m := MsgRequest{Model: c.Model, Stream: c.Stream, Temperature: c.Temperature, TopP: c.TopP}
	m.MaxTokens = c.MaxCompletionTokens
	if m.MaxTokens == 0 {
		m.MaxTokens = c.MaxTokens
	}
	if m.MaxTokens == 0 {
		m.MaxTokens = 8192
	}
	if len(c.Stop) > 0 {
		var one string
		if json.Unmarshal(c.Stop, &one) == nil {
			m.StopSequences = []string{one}
		} else {
			_ = json.Unmarshal(c.Stop, &m.StopSequences)
		}
	}
	for _, t := range c.Tools {
		m.Tools = append(m.Tools, Tool{Name: t.Function.Name, Description: t.Function.Description, InputSchema: schemaOrEmpty(t.Function.Parameters)})
	}
	m.ToolChoice = chatToolChoiceToMsg(c.ToolChoice)
	if c.ReasoningEffort != "" {
		m.Thinking = &Thinking{Type: "enabled", BudgetTokens: effortBudget(c.ReasoningEffort)}
	}

	replied := false // an assistant turn came: later instructions stay in place
	for _, cm := range c.Messages {
		switch cm.Role {
		case "system", "developer":
			if replied {
				appendReminder(&m.Messages, chatText(cm.Content))
				continue
			}
			m.System = append(m.System, Block{Type: "text", Text: chatText(cm.Content)})
		case "user":
			appendMsg(&m.Messages, "user", chatPartsToBlocks(cm.Content)...)
		case "assistant":
			replied = true
			var blocks []Block
			if cm.ReasoningContent != "" {
				blocks = append(blocks, Block{Type: "thinking", Thinking: cm.ReasoningContent})
			}
			if t := chatText(cm.Content); t != "" {
				blocks = append(blocks, Block{Type: "text", Text: t})
			}
			for _, tc := range cm.ToolCalls {
				blocks = append(blocks, Block{Type: "tool_use", ID: tc.ID, Name: tc.Function.Name, Input: argsOrEmpty(tc.Function.Arguments)})
			}
			if len(blocks) > 0 {
				appendMsg(&m.Messages, "assistant", blocks...)
			}
		case "tool":
			inner := Content(chatPartsToBlocks(cm.Content))
			appendMsg(&m.Messages, "user", Block{Type: "tool_result", ToolUseID: cm.ToolCallID, Content: &inner})
		}
	}
	return m, nil
}

// appendReminder puts a system or developer message that came after the
// first reply where it stood, as a user message telling it as the system's
// words: added to the top-level system it changed the prompt's start, so
// every turn after it missed the prompt cache, and the model read it out of
// its order (magpie's responses.go and chat.go).
func appendReminder(msgs *[]Message, text string) {
	if text == "" {
		return
	}
	appendMsg(msgs, "user", Block{Type: "text", Text: "<system-reminder>\n" + text + "\n</system-reminder>"})
}

// appendMsg adds blocks, merging into the last message when roles match, as
// Anthropic requires alternating roles.
func appendMsg(msgs *[]Message, role string, blocks ...Block) {
	if len(blocks) == 0 {
		return
	}
	if n := len(*msgs); n > 0 && (*msgs)[n-1].Role == role {
		(*msgs)[n-1].Content = append((*msgs)[n-1].Content, blocks...)
		return
	}
	*msgs = append(*msgs, Message{Role: role, Content: blocks})
}

func chatText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var sb strings.Builder
		for _, p := range v {
			if pm, ok := p.(map[string]any); ok {
				if t, ok := pm["text"].(string); ok {
					sb.WriteString(t)
				}
			}
		}
		return sb.String()
	}
	return ""
}

func chatPartsToBlocks(content any) []Block {
	switch v := content.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []Block{{Type: "text", Text: v}}
	case []any:
		var out []Block
		for _, p := range v {
			pm, _ := p.(map[string]any)
			switch pm["type"] {
			case "text", "input_text", "output_text":
				if t, _ := pm["text"].(string); t != "" {
					out = append(out, Block{Type: "text", Text: t})
				}
			case "image_url":
				var u string
				switch iu := pm["image_url"].(type) {
				case string:
					u = iu
				case map[string]any:
					u, _ = iu["url"].(string)
				}
				if src := imageSourceFromURL(u); src != nil {
					out = append(out, Block{Type: "image", Source: src})
				}
			}
		}
		return out
	}
	return nil
}

// imageSourceFromURL turns a data: URL into a base64 source, else a URL source.
func imageSourceFromURL(u string) *ImageSource {
	if u == "" {
		return nil
	}
	if rest, ok := strings.CutPrefix(u, "data:"); ok {
		meta, data, found := strings.Cut(rest, ",")
		if !found {
			return nil
		}
		mt := strings.TrimSuffix(meta, ";base64")
		return &ImageSource{Type: "base64", MediaType: mt, Data: data}
	}
	return &ImageSource{Type: "url", URL: u}
}

// imageURL renders an image source as a URL, data: for base64.
func imageURL(s *ImageSource) string {
	if s == nil {
		return ""
	}
	if s.Type == "base64" {
		return "data:" + s.MediaType + ";base64," + s.Data
	}
	return s.URL
}

func chatToolChoiceToMsg(raw json.RawMessage) *ToolChoice {
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		switch s {
		case "required":
			return &ToolChoice{Type: "any"}
		case "none":
			return &ToolChoice{Type: "none"}
		default:
			return &ToolChoice{Type: "auto"}
		}
	}
	var obj struct {
		Function struct{ Name string } `json:"function"`
		Name     string                `json:"name"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		name := obj.Function.Name
		if name == "" {
			name = obj.Name
		}
		if name != "" {
			return &ToolChoice{Type: "tool", Name: name}
		}
	}
	return nil
}

func schemaOrEmpty(s json.RawMessage) json.RawMessage {
	if len(s) == 0 || string(s) == "null" {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return s
}

func argsOrEmpty(a string) json.RawMessage {
	a = strings.TrimSpace(a)
	if a == "" || !json.Valid([]byte(a)) {
		return json.RawMessage("{}")
	}
	return json.RawMessage(a)
}

func effortBudget(effort string) int {
	switch effort {
	case "minimal", "low":
		return 2048
	case "high":
		return 24576
	case "xhigh", "max":
		return 32000
	}
	return 8192
}

func budgetEffort(budget int) string {
	switch {
	case budget <= 4096:
		return "low"
	case budget <= 12000:
		return "medium"
	}
	return "high"
}

// ---- Anthropic request -> Chat request (upstream) ----

// MessagesToChat converts the hub request for a chat-format upstream.
func MessagesToChat(m MsgRequest) ChatRequest {
	c := ChatRequest{Model: m.Model, Stream: true, StreamOptions: &StreamOptions{IncludeUsage: true},
		MaxTokens: m.MaxTokens, Temperature: m.Temperature, TopP: m.TopP}
	if len(m.StopSequences) > 0 {
		c.Stop, _ = json.Marshal(m.StopSequences)
	}
	if t := m.System.Text(); t != "" {
		c.Messages = append(c.Messages, ChatMessage{Role: "system", Content: t})
	}
	for _, t := range m.Tools {
		if t.Type != "" && t.Type != "custom" {
			continue // server tools exist only on Anthropic
		}
		c.Tools = append(c.Tools, ChatTool{Type: "function", Function: ChatToolDef{Name: t.Name, Description: t.Description, Parameters: schemaOrEmpty(t.InputSchema)}})
	}
	if tc := m.ToolChoice; tc != nil && len(c.Tools) > 0 {
		switch tc.Type {
		case "any":
			c.ToolChoice = json.RawMessage(`"required"`)
		case "none":
			c.ToolChoice = json.RawMessage(`"none"`)
		case "tool":
			c.ToolChoice, _ = json.Marshal(map[string]any{"type": "function", "function": map[string]string{"name": tc.Name}})
		}
	}
	if m.Thinking != nil && m.Thinking.Type == "enabled" {
		c.ReasoningEffort = budgetEffort(m.Thinking.BudgetTokens)
	}

	for _, msg := range m.Messages {
		if msg.Role == "assistant" {
			am := ChatMessage{Role: "assistant"}
			var text strings.Builder
			for _, b := range msg.Content {
				switch b.Type {
				case "text":
					text.WriteString(b.Text)
				case "thinking":
					am.ReasoningContent += b.Thinking
				case "tool_use":
					am.ToolCalls = append(am.ToolCalls, ChatToolCall{ID: b.ID, Type: "function", Function: ChatFunction{Name: b.Name, Arguments: string(argsOrEmpty(string(b.Input)))}})
				}
			}
			if text.Len() > 0 {
				am.Content = text.String()
			}
			c.Messages = append(c.Messages, am)
			continue
		}
		// user: tool results become tool messages, the rest one user message.
		var parts, late []ChatPart
		flush := func() {
			if len(parts) == 0 {
				return
			}
			if len(parts) == 1 && parts[0].Type == "text" {
				c.Messages = append(c.Messages, ChatMessage{Role: "user", Content: parts[0].Text})
			} else {
				c.Messages = append(c.Messages, ChatMessage{Role: "user", Content: parts})
			}
			parts = nil
		}
		for _, b := range msg.Content {
			switch b.Type {
			case "text":
				parts = append(parts, ChatPart{Type: "text", Text: b.Text})
			case "image":
				parts = append(parts, ChatPart{Type: "image_url", ImageURL: &ImageURL{URL: imageURL(b.Source)}})
			case "tool_result":
				flush()
				c.Messages = append(c.Messages, ChatMessage{Role: "tool", ToolCallID: b.ToolUseID, Content: toolResultText(b)})
				// a tool message is text alone: its images go in the user
				// message after the tool messages, or the model never
				// saw them (magpie ed1148ab)
				if b.Content != nil {
					for _, rc := range *b.Content {
						if rc.Type == "image" && rc.Source != nil {
							late = append(late, ChatPart{Type: "image_url", ImageURL: &ImageURL{URL: imageURL(rc.Source)}})
						}
					}
				}
			}
		}
		parts = append(parts, late...)
		flush()
	}
	return c
}

// toolResultText flattens a tool_result's content to text.
func toolResultText(b Block) string {
	if b.Content == nil {
		return ""
	}
	var sb strings.Builder
	for _, c := range *b.Content {
		switch c.Type {
		case "text":
			sb.WriteString(c.Text)
		case "image":
			sb.WriteString("[image]")
		case "tool_reference":
			// a tool search's result: the tool is among the request's tools
			if sb.Len() > 0 {
				sb.WriteString("\n")
			}
			sb.WriteString("Tool loaded: " + c.ToolName)
		}
	}
	if b.IsError && sb.Len() > 0 {
		return "Error: " + sb.String()
	}
	return sb.String()
}

// ---- Chat upstream stream -> Anthropic events ----

// DecodeChatStream reads a chat-completions SSE body and emits hub events.
func DecodeChatStream(body io.Reader, model string, e *Emitter) error {
	r := NewSSEReader(body)
	stop := StopEndTurn
	keys := map[int]string{} // tool index -> call id
	var pc PromptCount
	for {
		ev, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if string(ev.Data) == "[DONE]" {
			break
		}
		if ue := chatStreamError(ev.Data); ue != nil {
			return ue
		}
		var ch ChatChunk
		if err := json.Unmarshal(ev.Data, &ch); err != nil {
			continue
		}
		if err := e.Start(orID(ch.ID), model); err != nil {
			return err
		}
		if ch.Usage != nil {
			// the prompt, read and write each the last a chunk named,
			// the input what they leave (PromptCount)
			u := pc.Fit(ch.Usage.Hub(), ch.Usage.PromptTokens > 0)
			e.Usage.InputTokens, e.Usage.CacheReadInputTokens, e.Usage.CacheCreationInputTokens = u.InputTokens, u.CacheReadInputTokens, u.CacheCreationInputTokens
			if u.OutputTokens > 0 {
				e.Usage.OutputTokens = u.OutputTokens
			}
		}
		for _, choice := range ch.Choices {
			d := choice.Delta
			if d != nil {
				if err := e.Thinking(d.ReasoningContent); err != nil {
					return err
				}
				if s, ok := d.Content.(string); ok {
					if err := e.Text(s); err != nil {
						return err
					}
				}
				for _, tc := range d.ToolCalls {
					idx := 0
					if tc.Index != nil {
						idx = *tc.Index
					}
					key := fmt.Sprint(idx)
					if _, seen := keys[idx]; !seen || (tc.ID != "" && keys[idx] != tc.ID) {
						id := tc.ID
						if id == "" {
							id = fmt.Sprintf("toolu_%d_%d", time.Now().UnixNano(), idx)
						}
						keys[idx] = id
						if err := e.ToolStart(key, id, tc.Function.Name); err != nil {
							return err
						}
					}
					if e.OpenToolKey() == key {
						if err := e.ToolArgs(tc.Function.Arguments); err != nil {
							return err
						}
					}
				}
			}
			if fr := choice.FinishReason; fr != nil && *fr != "" {
				stop = chatFinishToStop(*fr)
			}
		}
	}
	if err := e.Start(orID(""), model); err != nil {
		return err
	}
	return e.Stop(stop)
}

// chatStreamError is the error a Chat stream's chunk says instead of a
// delta ({"error":{"message":…,"code":…}}, or a bare string), nil for
// none. Read as a chunk with no choices it was passed over, and the
// stream ended as a whole, empty reply: no failover, a turn with nothing
// in it (magpie's chat.go, d847b796).
func chatStreamError(data []byte) *UpstreamError {
	var c struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &c) != nil || len(c.Error) == 0 || string(c.Error) == "null" {
		return nil
	}
	var msg string
	if json.Unmarshal(c.Error, &msg) == nil {
		return &UpstreamError{Code: "upstream_error", Message: msg}
	}
	var o struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	}
	_ = json.Unmarshal(c.Error, &o)
	ue := &UpstreamError{Code: o.Type, Message: o.Message}
	if o.Code != nil {
		ue.Code = fmt.Sprint(o.Code)
	}
	if ue.Code == "" {
		ue.Code = "upstream_error"
	}
	if ue.Message == "" {
		ue.Message = string(c.Error)
	}
	return ue
}

func chatFinishToStop(fr string) string {
	switch fr {
	case "length":
		return StopMaxTokens
	case "tool_calls", "function_call":
		return StopToolUse
	}
	return StopEndTurn
}

func stopToChatFinish(s string) string {
	switch s {
	case StopMaxTokens:
		return "length"
	case StopToolUse:
		return "tool_calls"
	}
	return "stop"
}

func orID(id string) string {
	if id != "" {
		return id
	}
	return fmt.Sprintf("msg_%d", time.Now().UnixNano())
}

// ---- Anthropic events -> Chat client stream ----

// ChatSink writes hub events as chat-completions chunks.
type ChatSink struct {
	W        *SSEWriter
	Model    string
	id       string
	created  int64
	toolIdx  map[int]int // block index -> tool call index
	nextTool int
	usage    Usage
}

func (s *ChatSink) chunk(d *ChatMessage, finish *string, usage *ChatUsage) error {
	ch := ChatChunk{ID: s.id, Object: "chat.completion.chunk", Created: s.created, Model: s.Model, Usage: usage}
	if d != nil || finish != nil {
		if d == nil {
			d = &ChatMessage{}
		}
		ch.Choices = []ChatChoice{{Index: 0, Delta: d, FinishReason: finish}}
	} else {
		ch.Choices = []ChatChoice{}
	}
	b, err := json.Marshal(ch)
	if err != nil {
		return err
	}
	return s.W.Write("", b)
}

func (s *ChatSink) Event(e StreamEvent) error {
	switch e.Type {
	case "message_start":
		s.id = "chatcmpl-" + strings.TrimPrefix(orID(e.Message.ID), "msg_")
		s.created = time.Now().Unix()
		s.toolIdx = map[int]int{}
		if e.Message != nil {
			mergeUsage(&s.usage, e.Message.Usage)
		}
		return s.chunk(&ChatMessage{Role: "assistant", Content: ""}, nil, nil)
	case "content_block_start":
		if b := e.ContentBlock; b != nil && b.Type == "tool_use" {
			i := s.nextTool
			s.nextTool++
			s.toolIdx[e.Index] = i
			return s.chunk(&ChatMessage{ToolCalls: []ChatToolCall{{Index: &i, ID: b.ID, Type: "function", Function: ChatFunction{Name: b.Name, Arguments: ""}}}}, nil, nil)
		}
	case "content_block_delta":
		d := e.Delta
		switch d.Type {
		case "text_delta":
			return s.chunk(&ChatMessage{Content: d.Text}, nil, nil)
		case "thinking_delta":
			return s.chunk(&ChatMessage{ReasoningContent: d.Thinking}, nil, nil)
		case "input_json_delta":
			i := s.toolIdx[e.Index]
			return s.chunk(&ChatMessage{ToolCalls: []ChatToolCall{{Index: &i, Function: ChatFunction{Arguments: d.PartialJSON}}}}, nil, nil)
		}
	case "message_delta":
		if e.Usage != nil {
			mergeUsage(&s.usage, *e.Usage)
		}
		fr := stopToChatFinish(e.Delta.StopReason)
		return s.chunk(nil, &fr, nil)
	case "message_stop":
		u := chatUsage(s.usage)
		if err := s.chunk(nil, nil, &u); err != nil {
			return err
		}
		return s.W.Write("", []byte("[DONE]"))
	case "error":
		b, _ := json.Marshal(map[string]any{"error": map[string]string{"message": e.Error.Message, "type": e.Error.Type}})
		return s.W.Write("", b)
	}
	return nil
}

func chatUsage(u Usage) ChatUsage {
	in := u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
	cu := ChatUsage{PromptTokens: in, CompletionTokens: u.OutputTokens, TotalTokens: in + u.OutputTokens}
	if u.CacheReadInputTokens > 0 || u.CacheCreationInputTokens > 0 {
		cu.PromptTokensDetails = &ChatPromptDetails{CachedTokens: u.CacheReadInputTokens, CacheWriteTokens: u.CacheCreationInputTokens}
	}
	return cu
}

// MessagesRespToChat converts a whole hub response for a non-streaming client.
func MessagesRespToChat(r MsgResponse) ChatChunk {
	msg := &ChatMessage{Role: "assistant"}
	var text strings.Builder
	for _, b := range r.Content {
		switch b.Type {
		case "text":
			text.WriteString(b.Text)
		case "thinking":
			msg.ReasoningContent += b.Thinking
		case "tool_use":
			msg.ToolCalls = append(msg.ToolCalls, ChatToolCall{ID: b.ID, Type: "function", Function: ChatFunction{Name: b.Name, Arguments: string(argsOrEmpty(string(b.Input)))}})
		}
	}
	msg.Content = text.String()
	fr := stopToChatFinish(r.StopReason)
	u := chatUsage(r.Usage)
	return ChatChunk{ID: "chatcmpl-" + strings.TrimPrefix(r.ID, "msg_"), Object: "chat.completion", Created: time.Now().Unix(),
		Model: r.Model, Choices: []ChatChoice{{Index: 0, Message: msg, FinishReason: &fr}}, Usage: &u}
}
