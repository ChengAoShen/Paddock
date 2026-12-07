package translate

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// ---- hub request -> Gemini request (upstream) ----

// MessagesToGemini converts the hub request for a Gemini upstream. Tool
// schemas go as parametersJsonSchema and tool results as {"output": ...}
// ({"error": ...}); a provider that wants otherwise reshapes the body.
// Calls are named by id in functionCall/functionResponse so a provider can
// pair them; thinking is not sent back.
func MessagesToGemini(m MsgRequest) GeminiRequest {
	var r GeminiRequest
	if sys := m.System.Text(); sys != "" {
		r.SystemInstruction = &GeminiContent{Role: "user", Parts: []GeminiPart{{Text: sys}}}
	}
	names := map[string]string{} // tool_use id -> name, for results
	for _, msg := range m.Messages {
		role := "user"
		if msg.Role == "assistant" {
			role = "model"
		}
		var parts []GeminiPart
		for _, b := range msg.Content {
			switch b.Type {
			case "text":
				if b.Text != "" {
					parts = append(parts, GeminiPart{Text: b.Text})
				}
			case "image":
				if p, ok := geminiMedia(b.Source); ok {
					parts = append(parts, p)
				}
			case "tool_use":
				names[b.ID] = b.Name
				parts = append(parts, GeminiPart{FunctionCall: &GeminiFunctionCall{ID: b.ID, Name: b.Name, Args: argsOrEmpty(string(b.Input))}})
			case "tool_result":
				key := "output"
				if b.IsError {
					key = "error"
				}
				resp, _ := json.Marshal(map[string]string{key: toolResultText(b)})
				parts = append(parts, GeminiPart{FunctionResponse: &GeminiFunctionResponse{ID: b.ToolUseID, Name: names[b.ToolUseID], Response: resp}})
				if b.Content != nil {
					for _, c := range *b.Content {
						if c.Type == "image" {
							if p, ok := geminiMedia(c.Source); ok {
								parts = append(parts, p)
							}
						}
					}
				}
			}
		}
		if len(parts) == 0 {
			continue
		}
		if n := len(r.Contents); n > 0 && r.Contents[n-1].Role == role {
			r.Contents[n-1].Parts = append(r.Contents[n-1].Parts, parts...)
			continue
		}
		r.Contents = append(r.Contents, GeminiContent{Role: role, Parts: parts})
	}
	var decls []GeminiFunctionDecl
	for _, t := range m.Tools {
		if t.Type != "" && t.Type != "custom" {
			continue
		}
		decls = append(decls, GeminiFunctionDecl{Name: t.Name, Description: t.Description, ParametersJSONSchema: schemaOrEmpty(t.InputSchema)})
	}
	if len(decls) > 0 {
		r.Tools = []GeminiTool{{FunctionDeclarations: decls}}
		if tc := m.ToolChoice; tc != nil {
			fc := &GeminiFunctionCalling{Mode: "AUTO"}
			switch tc.Type {
			case "any":
				fc.Mode = "ANY"
			case "tool":
				fc.Mode, fc.AllowedFunctionNames = "ANY", []string{tc.Name}
			case "none":
				fc.Mode = "NONE"
			}
			r.ToolConfig = &GeminiToolConfig{FunctionCallingConfig: fc}
		}
	}
	gc := &GeminiGenConfig{Temperature: m.Temperature, TopP: m.TopP, StopSequences: m.StopSequences}
	if m.MaxTokens > 0 {
		gc.MaxOutputTokens = m.MaxTokens
	}
	if m.TopK != nil {
		k := float64(*m.TopK)
		gc.TopK = &k
	}
	if t := m.Thinking; t != nil && t.Type != "disabled" {
		th := &GeminiThinking{IncludeThoughts: true}
		if t.BudgetTokens > 0 {
			b := t.BudgetTokens
			th.ThinkingBudget = &b
		}
		gc.ThinkingConfig = th
	}
	r.GenerationConfig = gc
	return r
}

func geminiMedia(src *ImageSource) (GeminiPart, bool) {
	if src == nil {
		return GeminiPart{}, false
	}
	switch src.Type {
	case "base64":
		return GeminiPart{InlineData: &GeminiBlob{MimeType: src.MediaType, Data: src.Data}}, true
	case "url":
		if strings.HasPrefix(src.URL, "data:") {
			if s := imageSourceFromURL(src.URL); s != nil && s.Type == "base64" {
				return GeminiPart{InlineData: &GeminiBlob{MimeType: s.MediaType, Data: s.Data}}, true
			}
		}
		return GeminiPart{FileData: &GeminiFile{FileURI: src.URL}}, true
	}
	return GeminiPart{}, false
}

// ---- Gemini upstream stream -> hub events ----

// DecodeGeminiStream reads a streamGenerateContent?alt=sse body (chunks
// bare, or wrapped as {"response": ...} by Code Assist) and emits hub events.
func DecodeGeminiStream(body io.Reader, model string, e *Emitter) error {
	rd := NewSSEReader(body)
	stop := ""
	calls := 0
	id := ""
	for {
		ev, err := rd.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		var wrap struct {
			Response *GeminiResponse `json:"response"`
			Error    *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
				Status  string `json:"status"`
			} `json:"error"`
		}
		if json.Unmarshal(ev.Data, &wrap) != nil {
			continue
		}
		if wrap.Error != nil {
			return &UpstreamError{Code: strings.ToLower(wrap.Error.Status), Message: wrap.Error.Message}
		}
		chunk := wrap.Response
		if chunk == nil {
			var bare GeminiResponse
			if json.Unmarshal(ev.Data, &bare) != nil {
				continue
			}
			chunk = &bare
		}
		if id == "" {
			id = chunk.ResponseID
			if id == "" {
				id = "gemini"
			}
		}
		if u := chunk.UsageMetadata; u != nil {
			e.Usage.InputTokens = u.PromptTokenCount - u.CachedContentTokenCount
			e.Usage.CacheReadInputTokens = u.CachedContentTokenCount
			e.Usage.OutputTokens = u.TotalTokenCount - u.PromptTokenCount
			if e.Usage.OutputTokens < u.CandidatesTokenCount {
				e.Usage.OutputTokens = u.CandidatesTokenCount
			}
		}
		if err := e.Start("msg_"+id, model); err != nil {
			return err
		}
		for _, c := range chunk.Candidates {
			for _, p := range c.Content.Parts {
				switch {
				case p.FunctionCall != nil:
					calls++
					cid := p.FunctionCall.ID
					if cid == "" {
						cid = fmt.Sprintf("call_%s_%d", id, calls)
					}
					if err := e.ToolStart(cid, cid, p.FunctionCall.Name); err != nil {
						return err
					}
					if err := e.ToolArgs(string(argsOrEmpty(string(p.FunctionCall.Args)))); err != nil {
						return err
					}
					if err := e.CloseBlock(); err != nil {
						return err
					}
				case p.Thought:
					if err := e.Thinking(p.Text); err != nil {
						return err
					}
				case p.Text != "":
					if err := e.Text(p.Text); err != nil {
						return err
					}
				}
			}
			switch c.FinishReason {
			case "":
			case "MAX_TOKENS":
				stop = StopMaxTokens
			case "STOP":
				stop = StopEndTurn
			case "SAFETY", "RECITATION", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII", "MALFORMED_FUNCTION_CALL":
				if !e.Started() || stop == "" {
					stop = StopEndTurn
				}
			default:
				stop = StopEndTurn
			}
		}
	}
	if !e.Started() {
		return fmt.Errorf("upstream closed the stream without a reply")
	}
	if calls > 0 {
		stop = StopToolUse
	}
	if stop == "" {
		stop = StopEndTurn
	}
	return e.Stop(stop)
}
