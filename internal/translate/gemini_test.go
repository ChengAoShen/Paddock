package translate

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGeminiToMessages(t *testing.T) {
	raw := `{
	 "systemInstruction":{"parts":[{"text":"be brief"}]},
	 "contents":[
	  {"role":"user","parts":[{"text":"list files"},{"inlineData":{"mimeType":"image/png","data":"AAAA"}}]},
	  {"role":"model","parts":[{"text":"thinking","thought":true,"thoughtSignature":"SIG"},{"functionCall":{"name":"ls","args":{"path":"."}}}]},
	  {"role":"user","parts":[{"functionResponse":{"name":"ls","response":{"output":"a.go"}}}]}
	 ],
	 "tools":[{"functionDeclarations":[{"name":"ls","description":"list","parameters":{"type":"OBJECT","properties":{"path":{"type":"STRING"}}}}]},{"googleSearch":{}}],
	 "toolConfig":{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["ls"]}},
	 "generationConfig":{"maxOutputTokens":1000,"temperature":0.5,"thinkingConfig":{"thinkingBudget":2048}}}`
	var r GeminiRequest
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatal(err)
	}
	m, err := GeminiToMessages("glm/glm-5", true, r)
	if err != nil {
		t.Fatal(err)
	}
	if m.Model != "glm/glm-5" || !m.Stream || m.MaxTokens != 1000 || m.System.Text() != "be brief" || m.Thinking.BudgetTokens != 2048 {
		t.Fatalf("request %+v", m)
	}
	if len(m.Tools) != 1 || !strings.Contains(string(m.Tools[0].InputSchema), `"type":"object"`) || m.ToolChoice.Name != "ls" {
		t.Fatalf("tools %+v %+v", m.Tools, m.ToolChoice)
	}
	if len(m.Messages) != 3 {
		t.Fatalf("messages %+v", m.Messages)
	}
	if b := m.Messages[0].Content; len(b) != 2 || b[1].Type != "image" || b[1].Source.MediaType != "image/png" {
		t.Fatalf("user %+v", b)
	}
	a := m.Messages[1].Content
	if len(a) != 2 || a[0].Type != "thinking" || a[0].Signature != "SIG" || a[1].Type != "tool_use" {
		t.Fatalf("assistant %+v", a)
	}
	tr := m.Messages[2].Content[0]
	if tr.Type != "tool_result" || tr.ToolUseID != a[1].ID || (*tr.Content)[0].Text != "a.go" {
		t.Fatalf("tool result %+v (call id %s)", tr, a[1].ID)
	}
}

func TestGeminiSinkStream(t *testing.T) {
	rec := httptest.NewRecorder()
	s := &GeminiSink{W: NewSSEWriter(rec), Model: "m"}
	e := NewEmitter(s)
	e.Usage = Usage{InputTokens: 10, CacheReadInputTokens: 5}
	_ = e.Start("msg_1", "m")
	_ = e.Text("Hel")
	_ = e.Text("lo")
	_ = e.ToolStart("k", "call_1", "ls")
	_ = e.ToolArgs(`{"path":`)
	_ = e.ToolArgs(`"."}`)
	e.Usage.OutputTokens = 3
	_ = e.Stop(StopToolUse)

	var chunks []GeminiResponse
	rd := NewSSEReader(strings.NewReader(rec.Body.String()))
	for {
		ev, err := rd.Next()
		if err != nil {
			break
		}
		var c GeminiResponse
		if err := json.Unmarshal(ev.Data, &c); err != nil {
			t.Fatal(err)
		}
		chunks = append(chunks, c)
	}
	if len(chunks) != 4 {
		t.Fatalf("%d chunks: %s", len(chunks), rec.Body.String())
	}
	if chunks[0].Candidates[0].Content.Parts[0].Text != "Hel" {
		t.Fatalf("first %+v", chunks[0])
	}
	fc := chunks[2].Candidates[0].Content.Parts[0].FunctionCall
	if fc == nil || fc.Name != "ls" || string(fc.Args) != `{"path":"."}` {
		t.Fatalf("call %+v", chunks[2])
	}
	last := chunks[3]
	if last.Candidates[0].FinishReason != "STOP" || last.UsageMetadata.PromptTokenCount != 15 || last.UsageMetadata.CandidatesTokenCount != 3 {
		t.Fatalf("last %+v %+v", last, last.UsageMetadata)
	}
}
