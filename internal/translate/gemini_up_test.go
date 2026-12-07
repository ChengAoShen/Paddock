package translate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMessagesToGemini(t *testing.T) {
	inner := Content{{Type: "text", Text: "sunny"}}
	m := MsgRequest{System: SystemPrompt{{Type: "text", Text: "be brief"}}, MaxTokens: 100,
		Tools:      []Tool{{Name: "weather", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		ToolChoice: &ToolChoice{Type: "tool", Name: "weather"},
		Messages: []Message{
			{Role: "user", Content: Content{{Type: "text", Text: "weather?"}}},
			{Role: "assistant", Content: Content{{Type: "thinking", Thinking: "hmm"}, {Type: "tool_use", ID: "c1", Name: "weather", Input: json.RawMessage(`{"city":"Paris"}`)}}},
			{Role: "user", Content: Content{{Type: "tool_result", ToolUseID: "c1", Content: &inner}}},
		}}
	g := MessagesToGemini(m)
	if g.SystemInstruction == nil || g.SystemInstruction.Parts[0].Text != "be brief" || len(g.Contents) != 3 {
		t.Fatalf("%+v", g)
	}
	fc := g.Contents[1].Parts[0].FunctionCall
	fr := g.Contents[2].Parts[0].FunctionResponse
	if g.Contents[1].Role != "model" || fc == nil || fc.Name != "weather" || fr == nil || fr.Name != "weather" || string(fr.Response) != `{"output":"sunny"}` {
		t.Fatalf("%+v", g.Contents)
	}
	if g.ToolConfig.FunctionCallingConfig.Mode != "ANY" || g.Tools[0].FunctionDeclarations[0].Name != "weather" || g.GenerationConfig.MaxOutputTokens != 100 {
		t.Fatalf("%+v", g)
	}
}

func TestDecodeGeminiStreamEnveloped(t *testing.T) {
	body := `data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"think","thought":true}]}}],"responseId":"r1"}}

data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"Hello"}]}}]}}

data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"weather","args":{"city":"Paris"}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":3,"totalTokenCount":15,"cachedContentTokenCount":4}}}

`
	acc := &Accumulator{}
	if err := DecodeGeminiStream(strings.NewReader(body), "m", NewEmitter(acc)); err != nil {
		t.Fatal(err)
	}
	r := acc.Resp
	if len(r.Content) != 3 || r.Content[0].Type != "thinking" || r.Content[1].Text != "Hello" || r.Content[2].Name != "weather" ||
		string(r.Content[2].Input) != `{"city":"Paris"}` || r.StopReason != StopToolUse {
		t.Fatalf("%+v", r)
	}
	if r.Usage.InputTokens != 6 || r.Usage.CacheReadInputTokens != 4 || r.Usage.OutputTokens != 5 {
		t.Fatalf("usage %+v", r.Usage)
	}
}

func TestDecodeGeminiStreamError(t *testing.T) {
	err := DecodeGeminiStream(strings.NewReader("data: {\"error\":{\"code\":429,\"message\":\"quota\",\"status\":\"RESOURCE_EXHAUSTED\"}}\n\n"), "m", NewEmitter(&Accumulator{}))
	if err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatal(err)
	}
}
