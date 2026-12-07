package translate

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Gemini generateContent. Inbound, Gemini CLI points at the gateway and
// asks /v1beta/models/{model}:generateContent or
// :streamGenerateContent?alt=sse: requests become the hub format; hub
// events become Gemini responses, one chunk per delta. Upstream (Google's
// Code Assist for Antigravity and Gemini CLI sign-ins, gemini_up.go), the
// hub becomes a Gemini request and Gemini's stream becomes hub events.

// GeminiRequest is a generateContent request.
type GeminiRequest struct {
	Contents          []GeminiContent   `json:"contents"`
	SystemInstruction *GeminiContent    `json:"systemInstruction,omitempty"`
	Tools             []GeminiTool      `json:"tools,omitempty"`
	ToolConfig        *GeminiToolConfig `json:"toolConfig,omitempty"`
	GenerationConfig  *GeminiGenConfig  `json:"generationConfig,omitempty"`
}

// GeminiToolConfig is toolConfig.
type GeminiToolConfig struct {
	FunctionCallingConfig *GeminiFunctionCalling `json:"functionCallingConfig,omitempty"`
}

// GeminiFunctionCalling is functionCallingConfig.
type GeminiFunctionCalling struct {
	Mode                 string   `json:"mode"`
	AllowedFunctionNames []string `json:"allowedFunctionNames,omitempty"`
}

// GeminiContent is one turn.
type GeminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []GeminiPart `json:"parts"`
}

// GeminiPart is one part of a turn; one field is set.
type GeminiPart struct {
	Text             string                  `json:"text,omitempty"`
	Thought          bool                    `json:"thought,omitempty"`
	ThoughtSignature string                  `json:"thoughtSignature,omitempty"`
	InlineData       *GeminiBlob             `json:"inlineData,omitempty"`
	FileData         *GeminiFile             `json:"fileData,omitempty"`
	FunctionCall     *GeminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *GeminiFunctionResponse `json:"functionResponse,omitempty"`
}

// GeminiBlob is inline base64 data.
type GeminiBlob struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

// GeminiFile is data by URI.
type GeminiFile struct {
	MimeType string `json:"mimeType,omitempty"`
	FileURI  string `json:"fileUri"`
}

// GeminiFunctionCall is the model calling a tool.
type GeminiFunctionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

// GeminiFunctionResponse is a tool's result.
type GeminiFunctionResponse struct {
	ID       string          `json:"id,omitempty"`
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response,omitempty"`
}

// GeminiTool holds function declarations; Google's built-in tools
// (googleSearch, codeExecution) have no hub equivalent and are dropped.
type GeminiTool struct {
	FunctionDeclarations []GeminiFunctionDecl `json:"functionDeclarations,omitempty"`
}

// GeminiFunctionDecl declares one function.
type GeminiFunctionDecl struct {
	Name                 string          `json:"name"`
	Description          string          `json:"description,omitempty"`
	Parameters           json.RawMessage `json:"parameters,omitempty"`
	ParametersJSONSchema json.RawMessage `json:"parametersJsonSchema,omitempty"`
}

// GeminiGenConfig is generationConfig.
type GeminiGenConfig struct {
	MaxOutputTokens int             `json:"maxOutputTokens,omitempty"`
	Temperature     *float64        `json:"temperature,omitempty"`
	TopP            *float64        `json:"topP,omitempty"`
	TopK            *float64        `json:"topK,omitempty"`
	StopSequences   []string        `json:"stopSequences,omitempty"`
	ThinkingConfig  *GeminiThinking `json:"thinkingConfig,omitempty"`
}

// GeminiThinking is thinkingConfig.
type GeminiThinking struct {
	ThinkingBudget  *int   `json:"thinkingBudget,omitempty"`
	IncludeThoughts bool   `json:"includeThoughts,omitempty"`
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
}

// GeminiResponse is a generateContent response, or one streamed chunk.
type GeminiResponse struct {
	Candidates    []GeminiCandidate `json:"candidates"`
	UsageMetadata *GeminiUsage      `json:"usageMetadata,omitempty"`
	ModelVersion  string            `json:"modelVersion,omitempty"`
	ResponseID    string            `json:"responseId,omitempty"`
}

// GeminiCandidate is one answer.
type GeminiCandidate struct {
	Content      GeminiContent `json:"content"`
	FinishReason string        `json:"finishReason,omitempty"`
	Index        int           `json:"index"`
}

// GeminiUsage counts tokens; prompt includes cached tokens.
type GeminiUsage struct {
	PromptTokenCount        int `json:"promptTokenCount"`
	CandidatesTokenCount    int `json:"candidatesTokenCount"`
	TotalTokenCount         int `json:"totalTokenCount"`
	CachedContentTokenCount int `json:"cachedContentTokenCount,omitempty"`
}

// ---- Gemini request -> hub ----

// GeminiToMessages converts a request for model to the hub format.
// Function calls carry no id in older Gemini clients; one is made up and
// the next response of the same name answers it.
func GeminiToMessages(model string, stream bool, r GeminiRequest) (MsgRequest, error) {
	m := MsgRequest{Model: model, Stream: stream, MaxTokens: 8192}
	if gc := r.GenerationConfig; gc != nil {
		if gc.MaxOutputTokens > 0 {
			m.MaxTokens = gc.MaxOutputTokens
		}
		m.Temperature, m.TopP, m.StopSequences = gc.Temperature, gc.TopP, gc.StopSequences
		if gc.TopK != nil {
			k := int(*gc.TopK)
			m.TopK = &k
		}
		if tc := gc.ThinkingConfig; tc != nil {
			switch {
			case tc.ThinkingBudget != nil && *tc.ThinkingBudget > 0:
				m.Thinking = &Thinking{Type: "enabled", BudgetTokens: *tc.ThinkingBudget}
			case tc.ThinkingLevel != "":
				m.Thinking = &Thinking{Type: "enabled", BudgetTokens: effortBudget(strings.ToLower(tc.ThinkingLevel))}
			}
		}
	}
	if si := r.SystemInstruction; si != nil {
		for _, p := range si.Parts {
			if p.Text != "" {
				m.System = append(m.System, Block{Type: "text", Text: p.Text})
			}
		}
	}
	for _, t := range r.Tools {
		for _, fd := range t.FunctionDeclarations {
			schema := fd.ParametersJSONSchema
			if len(schema) == 0 {
				schema = lowerTypes(fd.Parameters)
			}
			m.Tools = append(m.Tools, Tool{Name: fd.Name, Description: fd.Description, InputSchema: schemaOrEmpty(schema)})
		}
	}
	if tc := r.ToolConfig; tc != nil && tc.FunctionCallingConfig != nil {
		switch fc := tc.FunctionCallingConfig; strings.ToUpper(fc.Mode) {
		case "ANY":
			if len(fc.AllowedFunctionNames) == 1 {
				m.ToolChoice = &ToolChoice{Type: "tool", Name: fc.AllowedFunctionNames[0]}
			} else {
				m.ToolChoice = &ToolChoice{Type: "any"}
			}
		case "NONE":
			m.ToolChoice = &ToolChoice{Type: "none"}
		case "AUTO", "VALIDATED":
			m.ToolChoice = &ToolChoice{Type: "auto"}
		}
	}

	pending := map[string][]string{} // function name -> call ids awaiting a response
	n := 0
	for _, c := range r.Contents {
		role := "user"
		if c.Role == "model" {
			role = "assistant"
		}
		var blocks []Block
		var thinking *Block
		flushThinking := func() {
			// A thought with no signature can't be replayed to a vendor
			// that signs thoughts; it is dropped.
			if thinking != nil && thinking.Signature != "" {
				blocks = append(blocks, *thinking)
			}
			thinking = nil
		}
		for _, p := range c.Parts {
			if p.Thought && role == "assistant" {
				if thinking == nil {
					thinking = &Block{Type: "thinking"}
				}
				thinking.Thinking += p.Text
				if p.ThoughtSignature != "" {
					thinking.Signature = p.ThoughtSignature
				}
				continue
			}
			flushThinking()
			switch {
			case p.FunctionCall != nil:
				id := p.FunctionCall.ID
				if id == "" {
					n++
					id = fmt.Sprintf("call_%s_%d", p.FunctionCall.Name, n)
				}
				pending[p.FunctionCall.Name] = append(pending[p.FunctionCall.Name], id)
				args := p.FunctionCall.Args
				if len(args) == 0 || string(args) == "null" {
					args = json.RawMessage("{}")
				}
				blocks = append(blocks, Block{Type: "tool_use", ID: id, Name: p.FunctionCall.Name, Input: args})
			case p.FunctionResponse != nil:
				fr := p.FunctionResponse
				id := fr.ID
				if q := pending[fr.Name]; len(q) > 0 {
					if id == "" {
						id = q[0]
					}
					pending[fr.Name] = removeID(q, id)
				}
				if id == "" {
					n++
					id = fmt.Sprintf("call_%s_%d", fr.Name, n)
				}
				inner := Content{{Type: "text", Text: functionResponseText(fr.Response)}}
				blocks = append(blocks, Block{Type: "tool_result", ToolUseID: id, Content: &inner})
				role = "user"
			case p.InlineData != nil:
				blocks = append(blocks, mediaBlock(p.InlineData.MimeType, &ImageSource{Type: "base64", MediaType: p.InlineData.MimeType, Data: p.InlineData.Data}))
			case p.FileData != nil:
				blocks = append(blocks, mediaBlock(p.FileData.MimeType, &ImageSource{Type: "url", URL: p.FileData.FileURI}))
			case p.Text != "":
				blocks = append(blocks, Block{Type: "text", Text: p.Text})
			}
		}
		flushThinking()
		appendMsg(&m.Messages, role, blocks...)
	}
	return m, nil
}

func removeID(q []string, id string) []string {
	for i, v := range q {
		if v == id {
			return append(q[:i:i], q[i+1:]...)
		}
	}
	return q
}

// mediaBlock is an image block for images, else a note naming the file.
func mediaBlock(mime string, src *ImageSource) Block {
	if strings.HasPrefix(mime, "image/") {
		return Block{Type: "image", Source: src}
	}
	what := src.URL
	if what == "" {
		what = "inline data"
	}
	return Block{Type: "text", Text: fmt.Sprintf("[attachment %s: %s]", mime, what)}
}

// functionResponseText is a tool result as text: Gemini CLI wraps it as
// {"output": "..."} (or "error"); anything else is passed as JSON.
func functionResponseText(raw json.RawMessage) string {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) == nil && len(obj) == 1 {
		for _, k := range []string{"output", "content", "result", "error"} {
			var s string
			if v, ok := obj[k]; ok && json.Unmarshal(v, &s) == nil {
				return s
			}
		}
	}
	return string(raw)
}

// lowerTypes rewrites OpenAPI-style "type": "OBJECT" to JSON Schema's
// lowercase, as older Gemini clients send their schemas.
func lowerTypes(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if s, ok := e.(string); ok && k == "type" {
					x[k] = strings.ToLower(s)
				} else {
					walk(e)
				}
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	b, _ := json.Marshal(v)
	return b
}

// ---- hub -> Gemini response ----

func geminiFinish(stop string) string {
	if stop == StopMaxTokens {
		return "MAX_TOKENS"
	}
	return "STOP"
}

func geminiUsage(u Usage) *GeminiUsage {
	in := u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
	return &GeminiUsage{PromptTokenCount: in, CandidatesTokenCount: u.OutputTokens,
		TotalTokenCount: in + u.OutputTokens, CachedContentTokenCount: u.CacheReadInputTokens}
}

// MessagesRespToGemini converts a whole hub response.
func MessagesRespToGemini(r MsgResponse) GeminiResponse {
	var parts []GeminiPart
	for _, b := range r.Content {
		switch b.Type {
		case "text":
			parts = append(parts, GeminiPart{Text: b.Text})
		case "thinking":
			parts = append(parts, GeminiPart{Text: b.Thinking, Thought: true, ThoughtSignature: b.Signature})
		case "tool_use":
			parts = append(parts, GeminiPart{FunctionCall: &GeminiFunctionCall{ID: b.ID, Name: b.Name, Args: argsOrEmpty(string(b.Input))}})
		}
	}
	if parts == nil {
		parts = []GeminiPart{}
	}
	return GeminiResponse{Candidates: []GeminiCandidate{{Content: GeminiContent{Role: "model", Parts: parts}, FinishReason: geminiFinish(r.StopReason)}},
		UsageMetadata: geminiUsage(r.Usage), ModelVersion: r.Model, ResponseID: r.ID}
}

// GeminiSink writes hub events as Gemini SSE chunks (alt=sse). Text and
// thoughts go out as they come; a function call goes out whole when its
// block closes, as Gemini sends them.
type GeminiSink struct {
	W     *SSEWriter
	Model string
	id    string
	usage Usage
	tools map[int]*GeminiFunctionCall
	args  map[int]*strings.Builder
}

func (s *GeminiSink) send(parts []GeminiPart, finish string, usage *GeminiUsage) error {
	if parts == nil {
		parts = []GeminiPart{}
	}
	b, err := json.Marshal(GeminiResponse{Candidates: []GeminiCandidate{{Content: GeminiContent{Role: "model", Parts: parts}, FinishReason: finish}},
		UsageMetadata: usage, ModelVersion: s.Model, ResponseID: s.id})
	if err != nil {
		return err
	}
	return s.W.Write("", b)
}

func (s *GeminiSink) Event(e StreamEvent) error {
	switch e.Type {
	case "message_start":
		s.tools, s.args = map[int]*GeminiFunctionCall{}, map[int]*strings.Builder{}
		if e.Message != nil {
			s.id = e.Message.ID
			mergeUsage(&s.usage, e.Message.Usage)
		}
	case "content_block_start":
		if b := e.ContentBlock; b != nil && b.Type == "tool_use" {
			s.tools[e.Index] = &GeminiFunctionCall{ID: b.ID, Name: b.Name}
			s.args[e.Index] = &strings.Builder{}
		}
	case "content_block_delta":
		switch d := e.Delta; d.Type {
		case "text_delta":
			return s.send([]GeminiPart{{Text: d.Text}}, "", nil)
		case "thinking_delta":
			return s.send([]GeminiPart{{Text: d.Thinking, Thought: true}}, "", nil)
		case "signature_delta":
			return s.send([]GeminiPart{{Thought: true, ThoughtSignature: d.Signature}}, "", nil)
		case "input_json_delta":
			if sb := s.args[e.Index]; sb != nil {
				sb.WriteString(d.PartialJSON)
			}
		}
	case "content_block_stop":
		if fc := s.tools[e.Index]; fc != nil {
			fc.Args = argsOrEmpty(s.args[e.Index].String())
			delete(s.tools, e.Index)
			return s.send([]GeminiPart{{FunctionCall: fc}}, "", nil)
		}
	case "message_delta":
		if e.Usage != nil {
			mergeUsage(&s.usage, *e.Usage)
		}
		stop := ""
		if e.Delta != nil {
			stop = e.Delta.StopReason
		}
		return s.send(nil, geminiFinish(stop), geminiUsage(s.usage))
	case "error":
		b, _ := json.Marshal(map[string]any{"error": map[string]any{"code": 500, "message": e.Error.Message, "status": "INTERNAL"}})
		return s.W.Write("", b)
	}
	return nil
}
