package translate

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// ---- OpenAI Responses wire types (the subset agents use) ----

// RespRequest is a /v1/responses request.
type RespRequest struct {
	Model             string          `json:"model"`
	Instructions      string          `json:"instructions,omitempty"`
	Input             json.RawMessage `json:"input"`
	Tools             []RespTool      `json:"tools,omitempty"`
	ToolChoice        json.RawMessage `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool           `json:"parallel_tool_calls,omitempty"`
	Reasoning         *RespReasoning  `json:"reasoning,omitempty"`
	Store             *bool           `json:"store,omitempty"`
	Stream            bool            `json:"stream"`
	Include           []string        `json:"include,omitempty"`
	MaxOutputTokens   int             `json:"max_output_tokens,omitempty"`
	Temperature       *float64        `json:"temperature,omitempty"`
	TopP              *float64        `json:"top_p,omitempty"`
	PromptCacheKey    string          `json:"prompt_cache_key,omitempty"`
	// "in_memory" or "24h": how long the client asked its prompt cached
	PromptCacheRetention string          `json:"prompt_cache_retention,omitempty"`
	Text                 json.RawMessage `json:"text,omitempty"`
}

// RespReasoning sets reasoning effort.
type RespReasoning struct {
	Effort  string `json:"effort,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// RespTool is a function tool, or a namespace of them (Codex's MCP
// servers, namespace.go); other tool types are dropped.
type RespTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name,omitempty"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Strict      *bool           `json:"strict,omitempty"`
	Tools       []RespTool      `json:"tools,omitempty"` // a namespace's
	// "client" on Codex's tool_search (toolsearch.go)
	Execution string `json:"execution,omitempty"`
}

// RespItem is one input or output item.
type RespItem struct {
	Type    string `json:"type"` // message | function_call | function_call_output | reasoning
	ID      string `json:"id,omitempty"`
	Role    string `json:"role,omitempty"`
	Content any    `json:"content,omitempty"`
	Status  string `json:"status,omitempty"`
	CallID  string `json:"call_id,omitempty"`
	Name    string `json:"name,omitempty"`
	// a namespaced function's namespace (namespace.go)
	Namespace string `json:"namespace,omitempty"`
	// a JSON string on a function_call, an object on Codex's
	// tool_search_call (RespArgs)
	Args      RespArgs `json:"arguments,omitempty"`
	Execution string   `json:"execution,omitempty"`
	// a tool_search_output's: the tools Codex's search found
	Tools   []RespTool `json:"tools,omitempty"`
	Output  any        `json:"output,omitempty"`
	Summary []RespPart `json:"summary,omitempty"`
	// Encrypted reasoning, round-tripped as an Anthropic thinking signature.
	EncryptedContent string `json:"encrypted_content,omitempty"`
	// the arguments of a namespaced call that are sealed: none, [], on a
	// call named back (namespace.go)
	SealedArgs json.RawMessage `json:"encrypted_function_args,omitempty"`
}

// RespPart is a content part of a message or reasoning item.
type RespPart struct {
	Type     string `json:"type"` // input_text | output_text | input_image | summary_text
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

// RespUsage counts tokens.
type RespUsage struct {
	InputTokens        int               `json:"input_tokens"`
	OutputTokens       int               `json:"output_tokens"`
	TotalTokens        int               `json:"total_tokens"`
	InputTokensDetails *RespInputDetails `json:"input_tokens_details,omitempty"`
}

// RespInputDetails is what of the input was read from the cache and
// written to it.
type RespInputDetails struct {
	CachedTokens     int `json:"cached_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// RespObject is a response object.
type RespObject struct {
	ID         string     `json:"id"`
	Object     string     `json:"object"`
	CreatedAt  int64      `json:"created_at"`
	Status     string     `json:"status"`
	Model      string     `json:"model"`
	Output     []RespItem `json:"output"`
	Usage      *RespUsage `json:"usage,omitempty"`
	Incomplete *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details,omitempty"`
	// Error is what a response.failed says went wrong
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// sigPrefix marks a thinking signature that carries Responses encrypted reasoning.
const sigPrefix = "paddock-resp:"

// ---- Responses request -> Anthropic request (inbound) ----

// ResponsesToMessages converts a client's Responses request to the hub format.
func ResponsesToMessages(r RespRequest) (MsgRequest, error) {
	m := MsgRequest{Model: r.Model, Stream: r.Stream, MaxTokens: r.MaxOutputTokens, Temperature: r.Temperature, TopP: r.TopP}
	if m.MaxTokens == 0 {
		m.MaxTokens = 32000
	}
	if r.Instructions != "" {
		m.System = append(m.System, Block{Type: "text", Text: r.Instructions})
	}
	for _, t := range r.Tools {
		m.offerResp(t)
	}
	m.ToolChoice = respToolChoice(r.ToolChoice)
	if r.Reasoning != nil && r.Reasoning.Effort != "" && r.Reasoning.Effort != "none" {
		m.Thinking = &Thinking{Type: "enabled", BudgetTokens: effortBudget(r.Reasoning.Effort)}
		if m.MaxTokens <= m.Thinking.BudgetTokens {
			m.MaxTokens = m.Thinking.BudgetTokens + 8192
		}
	}

	var items []RespItem
	var s string
	if json.Unmarshal(r.Input, &s) == nil {
		items = []RespItem{{Type: "message", Role: "user", Content: s}}
	} else if err := json.Unmarshal(r.Input, &items); err != nil {
		return m, fmt.Errorf("input: %w", err)
	}

	var found []RespTool // what Codex's tool searches found (toolsearch.go)
	replied := false     // an assistant turn came: later instructions stay in place
	for _, it := range items {
		typ := it.Type
		if typ == "" && it.Role != "" {
			typ = "message"
		}
		switch typ {
		case "function_call", "reasoning", "tool_search_call":
			replied = true
		}
		switch typ {
		case "tool_search_call":
			appendMsg(&m.Messages, "assistant", Block{Type: "tool_use", ID: it.CallID, Name: toolSearch, Input: argsOrEmpty(string(it.Args))})
		case "tool_search_output":
			found = append(found, it.Tools...)
			result := Content{{Type: "text", Text: searchFound(it.Tools)}}
			appendMsg(&m.Messages, "user", Block{Type: "tool_result", ToolUseID: it.CallID, Content: &result})
		case "message":
			switch it.Role {
			case "system", "developer":
				if replied {
					appendReminder(&m.Messages, respText(it.Content))
					break
				}
				m.System = append(m.System, Block{Type: "text", Text: respText(it.Content)})
			case "assistant":
				replied = true
				if t := respText(it.Content); t != "" {
					appendMsg(&m.Messages, "assistant", Block{Type: "text", Text: t})
				}
			default:
				appendMsg(&m.Messages, "user", respPartsToBlocks(it.Content)...)
			}
		case "reasoning":
			var sb strings.Builder
			for _, p := range it.Summary {
				sb.WriteString(p.Text)
			}
			if sig, ok := strings.CutPrefix(it.EncryptedContent, anthSigPrefix); ok {
				// an Anthropic signature Paddock handed the client in
				// encrypted_content goes back as it was signed; wrapped
				// again as Responses reasoning it reached Claude as
				// "paddock-resp:paddock-anth:…", an invalid signature
				appendMsg(&m.Messages, "assistant", Block{Type: "thinking", Thinking: sb.String(), Signature: sig})
			} else if it.EncryptedContent != "" || sb.Len() > 0 {
				appendMsg(&m.Messages, "assistant", Block{Type: "thinking", Thinking: sb.String(), Signature: sigPrefix + it.EncryptedContent})
			}
		case "function_call":
			name := it.Name
			if it.Namespace != "" {
				name = m.nameFlat(it.Namespace, it.Name)
			}
			appendMsg(&m.Messages, "assistant", Block{Type: "tool_use", ID: it.CallID, Name: name, Input: argsOrEmpty(string(it.Args))})
		case "function_call_output":
			var inner Content
			switch o := it.Output.(type) {
			case string:
				inner = Content{{Type: "text", Text: o}}
			default:
				inner = respPartsToBlocks(o)
			}
			appendMsg(&m.Messages, "user", Block{Type: "tool_result", ToolUseID: it.CallID, Content: &inner})
		}
	}
	// the tools found are offered after those sent, as Codex does not
	// send them again; one sent as well, or found twice, is offered once
	for _, t := range found {
		m.offerResp(t)
	}
	return m, nil
}

// offerResp offers a Responses tool to the hub: a function as it is, a
// namespace's functions flat, Codex's tool search as a function; a tool of
// a name already offered is not offered again.
func (m *MsgRequest) offerResp(t RespTool) {
	add := func(tool Tool) {
		for _, o := range m.Tools {
			if o.Name == tool.Name {
				return
			}
		}
		m.Tools = append(m.Tools, tool)
	}
	switch t.Type {
	case "function":
		add(Tool{Name: t.Name, Description: t.Description, InputSchema: schemaOrEmpty(t.Parameters)})
	case "namespace":
		// offered flat; the model's call is named back (namespace.go)
		for _, nt := range t.Tools {
			if nt.Type != "function" || nt.Name == "" || t.Name == "" {
				continue
			}
			add(Tool{Name: m.nameFlat(t.Name, nt.Name), Description: nt.Description, InputSchema: schemaOrEmpty(nt.Parameters)})
		}
	case toolSearch:
		if t.Execution == "client" {
			if m.Namespaced == nil {
				m.Namespaced = map[string]NSName{}
			}
			m.Namespaced[toolSearch] = NSName{Name: toolSearch, Search: true}
			add(Tool{Name: toolSearch, Description: t.Description, InputSchema: schemaOrEmpty(t.Parameters)})
		}
	}
}

// nameFlat is a namespaced function's flat name, remembered so the model's
// call to it goes back under its namespace.
func (m *MsgRequest) nameFlat(namespace, name string) string {
	flat := FlatName(namespace, name)
	if m.Namespaced == nil {
		m.Namespaced = map[string]NSName{}
	}
	m.Namespaced[flat] = NSName{Namespace: namespace, Name: name}
	return flat
}

// respToolChoice is a Responses tool_choice in the hub's terms; one naming
// a namespaced function names it flat.
func respToolChoice(raw json.RawMessage) *ToolChoice {
	var obj struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	}
	if json.Unmarshal(raw, &obj) == nil && obj.Namespace != "" && obj.Name != "" {
		return &ToolChoice{Type: "tool", Name: FlatName(obj.Namespace, obj.Name)}
	}
	return chatToolChoiceToMsg(raw)
}

func respText(content any) string {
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

func respPartsToBlocks(content any) []Block {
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
			case "input_text", "output_text", "text":
				if t, _ := pm["text"].(string); t != "" {
					out = append(out, Block{Type: "text", Text: t})
				}
			case "input_image":
				u, _ := pm["image_url"].(string)
				if src := imageSourceFromURL(u); src != nil {
					out = append(out, Block{Type: "image", Source: src})
				}
			}
		}
		return out
	}
	return nil
}

// ---- Anthropic request -> Responses request (upstream) ----

// MessagesToResponses converts the hub request for a Responses upstream.
func MessagesToResponses(m MsgRequest) RespRequest {
	f := false
	r := RespRequest{Model: m.Model, Stream: true, Store: &f, Instructions: m.System.Text(),
		Include: []string{"reasoning.encrypted_content"}}
	for _, t := range m.Tools {
		if t.Type != "" && t.Type != "custom" {
			continue
		}
		r.Tools = append(r.Tools, RespTool{Type: "function", Name: t.Name, Description: t.Description, Parameters: schemaOrEmpty(t.InputSchema)})
	}
	if tc := m.ToolChoice; tc != nil && len(r.Tools) > 0 {
		switch tc.Type {
		case "any":
			r.ToolChoice = json.RawMessage(`"required"`)
		case "none":
			r.ToolChoice = json.RawMessage(`"none"`)
		case "tool":
			r.ToolChoice, _ = json.Marshal(map[string]string{"type": "function", "name": tc.Name})
		default:
			r.ToolChoice = json.RawMessage(`"auto"`)
		}
	}
	if m.Thinking != nil && m.Thinking.Type != "disabled" {
		r.Reasoning = &RespReasoning{Effort: budgetEffort(m.Thinking.BudgetTokens), Summary: "auto"}
	}

	var items []RespItem
	for _, msg := range m.Messages {
		if msg.Role == "assistant" {
			for _, b := range msg.Content {
				switch b.Type {
				case "text":
					items = append(items, RespItem{Type: "message", Role: "assistant", Content: []RespPart{{Type: "output_text", Text: b.Text}}})
				case "thinking":
					// Only reasoning that came from a Responses upstream can go back.
					if enc, ok := strings.CutPrefix(b.Signature, sigPrefix); ok && enc != "" {
						it := RespItem{Type: "reasoning", EncryptedContent: enc, Summary: []RespPart{}}
						if b.Thinking != "" {
							it.Summary = []RespPart{{Type: "summary_text", Text: b.Thinking}}
						}
						items = append(items, it)
					}
				case "tool_use":
					items = append(items, RespItem{Type: "function_call", CallID: b.ID, Name: b.Name, Args: RespArgs(argsOrEmpty(string(b.Input)))})
				}
			}
			continue
		}
		var parts []RespPart
		flush := func() {
			if len(parts) > 0 {
				items = append(items, RespItem{Type: "message", Role: "user", Content: parts})
				parts = nil
			}
		}
		for _, b := range msg.Content {
			switch b.Type {
			case "text":
				parts = append(parts, RespPart{Type: "input_text", Text: b.Text})
			case "image":
				parts = append(parts, RespPart{Type: "input_image", ImageURL: imageURL(b.Source)})
			case "tool_result":
				flush()
				items = append(items, RespItem{Type: "function_call_output", CallID: b.ToolUseID, Output: toolResultOutput(b)})
			}
		}
		flush()
	}
	r.Input, _ = json.Marshal(items)
	return r
}

// toolResultOutput is a tool_result as a function_call_output's output:
// its text, or with images (Claude Code's Read of a picture, a screenshot
// tool's) a list of the text and the images, which the output may be. The
// images went as the word "[image]", unseen (magpie's responses.go).
func toolResultOutput(b Block) any {
	text := toolResultText(b)
	if b.Content == nil {
		return text
	}
	var out []RespPart
	for _, c := range *b.Content {
		if c.Type == "image" && c.Source != nil {
			out = append(out, RespPart{Type: "input_image", ImageURL: imageURL(c.Source)})
		}
	}
	if len(out) == 0 {
		return text
	}
	if t := strings.TrimSpace(strings.ReplaceAll(text, "[image]", "")); t != "" {
		out = append([]RespPart{{Type: "input_text", Text: text}}, out...)
	}
	return out
}

// ---- Responses upstream stream -> Anthropic events ----

type respEvent struct {
	Type     string      `json:"type"`
	Delta    string      `json:"delta"`
	ItemID   string      `json:"item_id"`
	Item     *RespItem   `json:"item"`
	Response *RespObject `json:"response"`
	Error    *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Message string `json:"message"`
}

// UpstreamError is an error the upstream reported inside a stream.
type UpstreamError struct {
	Code    string
	Message string
}

func (e *UpstreamError) Error() string { return e.Code + ": " + e.Message }

// DecodeResponsesStream reads a Responses SSE body and emits hub events.
func DecodeResponsesStream(body io.Reader, model string, e *Emitter) error {
	r := NewSSEReader(body)
	stop := StopEndTurn
	sawTool := false
	ended := false // response.completed or response.incomplete came
	for {
		ev, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		var re respEvent
		if err := json.Unmarshal(ev.Data, &re); err != nil {
			continue
		}
		if re.Type == "" {
			re.Type = ev.Event
		}
		switch re.Type {
		case "response.created":
			id := ""
			if re.Response != nil {
				id = re.Response.ID
			}
			if err := e.Start(orID(id), model); err != nil {
				return err
			}
		case "response.output_text.delta":
			if err := e.Start(orID(""), model); err != nil {
				return err
			}
			if err := e.Text(re.Delta); err != nil {
				return err
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if err := e.Start(orID(""), model); err != nil {
				return err
			}
			if err := e.Thinking(re.Delta); err != nil {
				return err
			}
		case "response.reasoning_summary_part.done":
			if err := e.Thinking("\n\n"); err != nil {
				return err
			}
		case "response.output_item.added":
			if re.Item != nil && re.Item.Type == "function_call" {
				if err := e.Start(orID(""), model); err != nil {
					return err
				}
				// a namespaced call goes into the hub flat, as the
				// request's function was (ResponsesToMessages)
				name := re.Item.Name
				if re.Item.Namespace != "" {
					name = FlatName(re.Item.Namespace, name)
				}
				if err := e.ToolStart(re.Item.ID, re.Item.CallID, name); err != nil {
					return err
				}
				sawTool = true
			}
		case "response.function_call_arguments.delta":
			if e.OpenToolKey() == re.ItemID {
				if err := e.ToolArgs(re.Delta); err != nil {
					return err
				}
			}
		case "response.output_item.done":
			if re.Item == nil {
				break
			}
			switch re.Item.Type {
			case "reasoning":
				if re.Item.EncryptedContent != "" {
					if err := e.Start(orID(""), model); err != nil {
						return err
					}
					// A reasoning item with no summary text still needs a block
					// to carry its encrypted content back on the next turn.
					if err := e.Thinking("​"); err != nil {
						return err
					}
					if err := e.Signature(sigPrefix + re.Item.EncryptedContent); err != nil {
						return err
					}
				}
				if err := e.CloseBlock(); err != nil {
					return err
				}
			case "function_call", "message":
				if err := e.CloseBlock(); err != nil {
					return err
				}
			}
		case "response.completed", "response.incomplete":
			ended = true
			if o := re.Response; o != nil {
				if o.Usage != nil {
					e.Usage = o.Usage.Hub()
				}
				if o.Incomplete != nil && o.Incomplete.Reason == "max_output_tokens" {
					stop = StopMaxTokens
				}
			}
		case "response.failed", "error":
			ue := &UpstreamError{Code: "upstream_error", Message: re.Message}
			if re.Error != nil {
				ue.Code, ue.Message = re.Error.Code, re.Error.Message
			}
			if o := re.Response; o != nil && o.Error != nil && ue.Message == "" {
				// response.failed carries its error in the response
				// (the code was lost: an overflow or a used-up plan read
				// as "upstream_error: response failed")
				ue.Code, ue.Message = o.Error.Code, o.Error.Message
			}
			if re.Response != nil && ue.Message == "" {
				ue.Message = "response failed"
			}
			return ue
		}
	}
	if !ended {
		// cut before the response ended (a proxy or the backend
		// closing early): a failure, not a whole reply whose text, or
		// nothing at all, counted as served (magpie 5b63dfd1, e4384fc3)
		return &UpstreamError{Code: "stream_cut", Message: "upstream closed the stream before the response ended"}
	}
	if sawTool && stop == StopEndTurn {
		stop = StopToolUse
	}
	if err := e.Start(orID(""), model); err != nil {
		return err
	}
	return e.Stop(stop)
}

// ---- Anthropic events -> Responses client stream ----

// ResponsesSink writes hub events as a Responses event stream.
type ResponsesSink struct {
	W     *SSEWriter
	Model string
	// Names are the request's namespaced functions by their flat names
	// (MsgRequest.Namespaced): a call to one goes out under its own name
	// and namespace.
	Names map[string]NSName

	id     string
	seq    int
	outIdx int
	blocks map[int]*respBlock
	output []RespItem
	usage  Usage
	stop   string
}

type respBlock struct {
	kind   string // text | thinking | tool
	itemID string
	outIdx int
	text   strings.Builder
	sig    string
	callID string
	name   string
	ns     string
	search bool // a call to Codex's tool search
}

func (s *ResponsesSink) send(typ string, fields map[string]any) error {
	fields["type"] = typ
	fields["sequence_number"] = s.seq
	s.seq++
	b, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.W.Write(typ, b)
}

func (s *ResponsesSink) obj(status string) RespObject {
	o := RespObject{ID: s.id, Object: "response", CreatedAt: time.Now().Unix(), Status: status, Model: s.Model, Output: s.output}
	if o.Output == nil {
		o.Output = []RespItem{}
	}
	if status == "completed" || status == "incomplete" {
		u := respUsage(s.usage)
		o.Usage = &u
		if status == "incomplete" {
			o.Incomplete = &struct {
				Reason string `json:"reason"`
			}{"max_output_tokens"}
		}
	}
	return o
}

func (s *ResponsesSink) Event(e StreamEvent) error {
	switch e.Type {
	case "message_start":
		s.id = "resp_" + strings.TrimPrefix(orID(e.Message.ID), "msg_")
		s.blocks = map[int]*respBlock{}
		mergeUsage(&s.usage, e.Message.Usage)
		if err := s.send("response.created", map[string]any{"response": s.obj("in_progress")}); err != nil {
			return err
		}
		return s.send("response.in_progress", map[string]any{"response": s.obj("in_progress")})
	case "content_block_start":
		b := e.ContentBlock
		rb := &respBlock{outIdx: s.outIdx}
		s.outIdx++
		s.blocks[e.Index] = rb
		switch b.Type {
		case "text":
			rb.kind, rb.itemID = "text", fmt.Sprintf("msg_%s_%d", s.id, e.Index)
			if err := s.send("response.output_item.added", map[string]any{"output_index": rb.outIdx,
				"item": map[string]any{"type": "message", "id": rb.itemID, "role": "assistant", "status": "in_progress", "content": []any{}}}); err != nil {
				return err
			}
			return s.send("response.content_part.added", map[string]any{"item_id": rb.itemID, "output_index": rb.outIdx, "content_index": 0,
				"part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}}})
		case "thinking", "redacted_thinking":
			rb.kind, rb.itemID = "thinking", fmt.Sprintf("rs_%s_%d", s.id, e.Index)
			if err := s.send("response.output_item.added", map[string]any{"output_index": rb.outIdx,
				"item": map[string]any{"type": "reasoning", "id": rb.itemID, "summary": []any{}}}); err != nil {
				return err
			}
			return s.send("response.reasoning_summary_part.added", map[string]any{"item_id": rb.itemID, "output_index": rb.outIdx, "summary_index": 0,
				"part": map[string]any{"type": "summary_text", "text": ""}})
		case "tool_use":
			rb.kind, rb.itemID, rb.callID, rb.name = "tool", fmt.Sprintf("fc_%s_%d", s.id, e.Index), b.ID, b.Name
			item := map[string]any{"type": "function_call", "id": rb.itemID, "call_id": b.ID, "name": b.Name, "arguments": "", "status": "in_progress"}
			if s.Names[b.Name].Search {
				// Codex runs its search from the item it knows it by;
				// its arguments go whole when the call is done
				rb.search, rb.itemID = true, fmt.Sprintf("tsc_%s_%d", s.id, e.Index)
				item = map[string]any{"type": "tool_search_call", "id": rb.itemID, "call_id": b.ID, "execution": "client", "arguments": map[string]any{}, "status": "in_progress"}
			} else if q, ok := named(s.Names, b.Name); ok {
				rb.name, rb.ns = q.Name, q.Namespace
				item["name"], item["namespace"], item["encrypted_function_args"] = q.Name, q.Namespace, noneSealed
			}
			return s.send("response.output_item.added", map[string]any{"output_index": rb.outIdx, "item": item})
		}
	case "content_block_delta":
		rb := s.blocks[e.Index]
		if rb == nil {
			return nil
		}
		d := e.Delta
		switch d.Type {
		case "text_delta":
			rb.text.WriteString(d.Text)
			return s.send("response.output_text.delta", map[string]any{"item_id": rb.itemID, "output_index": rb.outIdx, "content_index": 0, "delta": d.Text})
		case "thinking_delta":
			rb.text.WriteString(d.Thinking)
			return s.send("response.reasoning_summary_text.delta", map[string]any{"item_id": rb.itemID, "output_index": rb.outIdx, "summary_index": 0, "delta": d.Thinking})
		case "signature_delta":
			rb.sig += d.Signature
		case "input_json_delta":
			rb.text.WriteString(d.PartialJSON)
			if rb.search {
				return nil
			}
			return s.send("response.function_call_arguments.delta", map[string]any{"item_id": rb.itemID, "output_index": rb.outIdx, "delta": d.PartialJSON})
		}
	case "content_block_stop":
		rb := s.blocks[e.Index]
		if rb == nil {
			return nil
		}
		var item RespItem
		switch rb.kind {
		case "text":
			t := rb.text.String()
			if err := s.send("response.output_text.done", map[string]any{"item_id": rb.itemID, "output_index": rb.outIdx, "content_index": 0, "text": t}); err != nil {
				return err
			}
			item = RespItem{Type: "message", ID: rb.itemID, Role: "assistant", Status: "completed", Content: []map[string]any{{"type": "output_text", "text": t, "annotations": []any{}}}}
		case "thinking":
			t := rb.text.String()
			if err := s.send("response.reasoning_summary_text.done", map[string]any{"item_id": rb.itemID, "output_index": rb.outIdx, "summary_index": 0, "text": t}); err != nil {
				return err
			}
			item = RespItem{Type: "reasoning", ID: rb.itemID, Summary: []RespPart{{Type: "summary_text", Text: t}}}
			// Anthropic signatures ride in encrypted_content so the thinking
			// block can be sent back unchanged on the next turn.
			if enc, ok := strings.CutPrefix(rb.sig, sigPrefix); ok {
				item.EncryptedContent = enc
			} else if rb.sig != "" {
				item.EncryptedContent = anthSigPrefix + rb.sig
			}
		case "tool":
			args := rb.text.String()
			if args == "" {
				args = "{}"
			}
			if rb.search {
				item = searchCall(rb.itemID, rb.callID, args)
				break
			}
			if err := s.send("response.function_call_arguments.done", map[string]any{"item_id": rb.itemID, "output_index": rb.outIdx, "arguments": args}); err != nil {
				return err
			}
			item = RespItem{Type: "function_call", ID: rb.itemID, CallID: rb.callID, Name: rb.name, Namespace: rb.ns, Args: RespArgs(args), Status: "completed"}
			if rb.ns != "" {
				item.SealedArgs = noneSealed
			}
		}
		s.output = append(s.output, item)
		return s.send("response.output_item.done", map[string]any{"output_index": rb.outIdx, "item": item})
	case "message_delta":
		if e.Usage != nil {
			mergeUsage(&s.usage, *e.Usage)
		}
		if e.Delta != nil {
			s.stop = e.Delta.StopReason
		}
	case "message_stop":
		if s.stop == StopMaxTokens {
			return s.send("response.incomplete", map[string]any{"response": s.obj("incomplete")})
		}
		return s.send("response.completed", map[string]any{"response": s.obj("completed")})
	case "error":
		return s.send("response.failed", map[string]any{"response": map[string]any{"id": s.id, "status": "failed",
			"error": map[string]string{"code": e.Error.Type, "message": e.Error.Message}}})
	}
	return nil
}

// NotAnthropicSigned says a thinking block's signature is none of
// Anthropic's: none at all (a Chat upstream's reasoning_content), or
// another vendor's reasoning Paddock carries in it. Sent to Claude, either
// is a 400 "Invalid signature in thinking block".
func NotAnthropicSigned(sig string) bool {
	return sig == "" || strings.HasPrefix(sig, sigPrefix) || strings.HasPrefix(sig, anthSigPrefix)
}

// anthSigPrefix marks encrypted_content that carries an Anthropic signature.
const anthSigPrefix = "paddock-anth:"

func respUsage(u Usage) RespUsage {
	in := u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
	ru := RespUsage{InputTokens: in, OutputTokens: u.OutputTokens, TotalTokens: in + u.OutputTokens}
	if u.CacheReadInputTokens > 0 || u.CacheCreationInputTokens > 0 {
		ru.InputTokensDetails = &RespInputDetails{CachedTokens: u.CacheReadInputTokens, CacheWriteTokens: u.CacheCreationInputTokens}
	}
	return ru
}

// MessagesRespToResponses converts a whole hub response for a non-streaming
// client; names are the request's namespaced functions (MsgRequest.Namespaced).
func MessagesRespToResponses(r MsgResponse, names map[string]NSName) RespObject {
	s := &ResponsesSink{Model: r.Model, id: "resp_" + strings.TrimPrefix(r.ID, "msg_"), usage: r.Usage, stop: r.StopReason}
	for i, b := range r.Content {
		id := fmt.Sprintf("%s_%d", s.id, i)
		switch b.Type {
		case "text":
			s.output = append(s.output, RespItem{Type: "message", ID: "msg_" + id, Role: "assistant", Status: "completed",
				Content: []map[string]any{{"type": "output_text", "text": b.Text, "annotations": []any{}}}})
		case "thinking":
			it := RespItem{Type: "reasoning", ID: "rs_" + id, Summary: []RespPart{{Type: "summary_text", Text: b.Thinking}}}
			if enc, ok := strings.CutPrefix(b.Signature, sigPrefix); ok {
				it.EncryptedContent = enc
			} else if b.Signature != "" {
				it.EncryptedContent = anthSigPrefix + b.Signature
			}
			s.output = append(s.output, it)
		case "tool_use":
			it := RespItem{Type: "function_call", ID: "fc_" + id, CallID: b.ID, Name: b.Name, Args: RespArgs(argsOrEmpty(string(b.Input))), Status: "completed"}
			if names[b.Name].Search {
				it = searchCall("tsc_"+id, b.ID, string(it.Args))
			} else if q, ok := named(names, b.Name); ok {
				it.Name, it.Namespace, it.SealedArgs = q.Name, q.Namespace, noneSealed
			}
			s.output = append(s.output, it)
		}
	}
	status := "completed"
	if r.StopReason == StopMaxTokens {
		status = "incomplete"
	}
	return s.obj(status)
}
