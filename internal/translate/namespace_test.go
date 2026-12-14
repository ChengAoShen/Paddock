package translate

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// codexNamespaced is a request as Codex 0.172 sends it to a stand-in
// upstream with one MCP server ("echo", two tools), trimmed: its MCP tools
// in a namespace, and on the next turn its two parallel calls to them,
// each naming the namespace, with their outputs.
const codexNamespaced = `{
 "model": "fake-1", "stream": true, "tool_choice": "auto", "parallel_tool_calls": true,
 "tools": [
  {"type": "function", "name": "exec_command", "description": "Runs a command.", "strict": false, "parameters": {"type": "object", "properties": {"cmd": {"type": "string"}}}},
  {"type": "namespace", "name": "mcp__echo", "description": "Tools in the mcp__echo namespace.", "tools": [
   {"type": "function", "name": "say", "description": "Echo text back.", "strict": false, "parameters": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]}},
   {"type": "function", "name": "shout", "description": "Echo text in capitals.", "strict": false, "parameters": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]}}]},
  {"type": "web_search", "external_web_access": false}],
 "input": [
  {"type": "message", "role": "user", "content": [{"type": "input_text", "text": "call the echo tools"}]},
  {"type": "function_call", "status": "completed", "id": "fc_0", "name": "say", "namespace": "mcp__echo", "arguments": "{\"text\": \"hello\"}", "call_id": "call_0"},
  {"type": "function_call", "status": "completed", "id": "fc_1", "name": "shout", "namespace": "mcp__echo", "arguments": "{\"text\": \"loud\"}", "call_id": "call_1"},
  {"type": "function_call_output", "call_id": "call_0", "output": [{"type": "input_text", "text": "Wall time: 0.0030 seconds\nOutput:"}, {"type": "input_text", "text": "echo:hello"}]},
  {"type": "function_call_output", "call_id": "call_1", "output": [{"type": "input_text", "text": "echo:LOUD"}]}]}`

func namespacedHub(t *testing.T) MsgRequest {
	t.Helper()
	var r RespRequest
	if err := json.Unmarshal([]byte(codexNamespaced), &r); err != nil {
		t.Fatal(err)
	}
	m, err := ResponsesToMessages(r)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A namespace's functions reach every upstream format flat, and so do the
// calls to them already made; their results follow them by call id.
func TestNamespacedToolsGoFlat(t *testing.T) {
	m := namespacedHub(t)
	var names []string
	for _, tl := range m.Tools {
		names = append(names, tl.Name)
	}
	if strings.Join(names, ",") != "exec_command,mcp__echo__say,mcp__echo__shout" {
		t.Fatalf("tools %v", names)
	}
	if q := m.Namespaced["mcp__echo__shout"]; q != (NSName{Namespace: "mcp__echo", Name: "shout"}) || len(m.Namespaced) != 2 {
		t.Fatalf("namespaced %+v", m.Namespaced)
	}
	if len(m.Messages) != 3 {
		t.Fatalf("messages %+v", m.Messages)
	}
	calls := m.Messages[1].Content
	if len(calls) != 2 || calls[0].Name != "mcp__echo__say" || calls[1].Name != "mcp__echo__shout" || calls[1].ID != "call_1" {
		t.Fatalf("calls %+v", calls)
	}
	res := m.Messages[2].Content
	if len(res) != 2 || res[0].ToolUseID != "call_0" || !strings.Contains(toolResultText(res[0]), "echo:hello") {
		t.Fatalf("results %+v", res)
	}

	// the formats the gateway sends a Responses request on as
	anth, _ := json.Marshal(m)
	chat, _ := json.Marshal(MessagesToChat(m))
	gem, _ := json.Marshal(MessagesToGemini(m))
	resp, _ := json.Marshal(MessagesToResponses(m))
	for f, b := range map[string][]byte{"anthropic": anth, "chat": chat, "gemini": gem, "responses": resp} {
		s := string(b)
		if strings.Contains(s, `"namespace"`) || strings.Contains(s, "Namespaced") {
			t.Errorf("%s: a namespace left in %s", f, s)
		}
		if strings.Count(s, "mcp__echo__say") < 2 || strings.Count(s, "mcp__echo__shout") < 2 {
			t.Errorf("%s: the tool or its call is missing: %s", f, s)
		}
	}
}

// The model's calls to the flat names go back to Codex under their own
// name and namespace, whatever format the upstream answered in, two in
// parallel; a plain function keeps its name.
func TestNamespacedCallsComeBack(t *testing.T) {
	m := namespacedHub(t)
	streams := map[string]func(*ResponsesSink) error{
		"anthropic": func(s *ResponsesSink) error {
			return DecodeAnthropicStream(strings.NewReader(sse(
				`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":5}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_a","name":"mcp__echo__say","input":{}}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"text\":\"hi\"}"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_b","name":"mcp__echo__shout","input":{}}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"text\":\"yo\"}"}}`,
				`{"type":"content_block_stop","index":1}`,
				`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_c","name":"exec_command","input":{}}}`,
				`{"type":"content_block_stop","index":2}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}`,
				`{"type":"message_stop"}`)), s)
		},
		"chat": func(s *ResponsesSink) error {
			return DecodeChatStream(strings.NewReader(sse(
				`{"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"toolu_a","type":"function","function":{"name":"mcp__echo__say","arguments":"{\"text\":\"hi\"}"}}]}}]}`,
				`{"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"toolu_b","type":"function","function":{"name":"mcp__echo__shout","arguments":"{\"text\":\"yo\"}"}}]}}]}`,
				`{"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":2,"id":"toolu_c","type":"function","function":{"name":"exec_command","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`,
				`[DONE]`)), "m", NewEmitter(s))
		},
		"gemini": func(s *ResponsesSink) error {
			return DecodeGeminiStream(strings.NewReader(sse(
				`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"mcp__echo__say","args":{"text":"hi"}}},{"functionCall":{"name":"mcp__echo__shout","args":{"text":"yo"}}},{"functionCall":{"name":"exec_command","args":{}}}]},"finishReason":"STOP"}]}`)), "m", NewEmitter(s))
		},
		// an OpenAI Responses upstream names the namespace itself
		"responses": func(s *ResponsesSink) error {
			return DecodeResponsesStream(strings.NewReader(sse(
				`{"type":"response.created","response":{"id":"resp_1"}}`,
				`{"type":"response.output_item.added","item":{"type":"function_call","id":"fc_a","call_id":"toolu_a","name":"say","namespace":"mcp__echo"}}`,
				`{"type":"response.function_call_arguments.delta","item_id":"fc_a","delta":"{\"text\":\"hi\"}"}`,
				`{"type":"response.output_item.done","item":{"type":"function_call","id":"fc_a"}}`,
				`{"type":"response.output_item.added","item":{"type":"function_call","id":"fc_b","call_id":"toolu_b","name":"shout","namespace":"mcp__echo"}}`,
				`{"type":"response.output_item.done","item":{"type":"function_call","id":"fc_b"}}`,
				`{"type":"response.output_item.added","item":{"type":"function_call","id":"fc_c","call_id":"toolu_c","name":"exec_command"}}`,
				`{"type":"response.output_item.done","item":{"type":"function_call","id":"fc_c"}}`,
				`{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":1,"output_tokens":1}}}`)), "m", NewEmitter(s))
		},
	}
	for f, run := range streams {
		w := httptest.NewRecorder()
		s := &ResponsesSink{W: NewSSEWriter(w), Model: "m", Names: m.Namespaced}
		if err := run(s); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		added, done, final := respCalls(t, w.Body.String())
		for what, got := range map[string][]RespItem{"added": added, "done": done, "completed": final} {
			if len(got) != 3 {
				t.Fatalf("%s %s: %+v\n%s", f, what, got, w.Body.String())
			}
			if got[0].Namespace != "mcp__echo" || got[0].Name != "say" || got[1].Namespace != "mcp__echo" || got[1].Name != "shout" {
				t.Errorf("%s %s: calls not named back: %+v", f, what, got)
			}
			if string(got[0].SealedArgs) != "[]" {
				t.Errorf("%s %s: no encrypted_function_args: %+v", f, what, got[0])
			}
			if got[2].Namespace != "" || got[2].Name != "exec_command" || got[2].SealedArgs != nil {
				t.Errorf("%s %s: a plain function changed: %+v", f, what, got[2])
			}
		}
		if !strings.Contains(string(done[1].Args), "yo") && f != "responses" {
			t.Errorf("%s: arguments lost: %+v", f, done[1])
		}
	}

	// a whole reply for a client that did not stream
	o := MessagesRespToResponses(MsgResponse{ID: "msg_1", Content: []Block{
		{Type: "tool_use", ID: "toolu_a", Name: "mcp__echo__say", Input: json.RawMessage(`{"text":"hi"}`)},
		{Type: "tool_use", ID: "toolu_c", Name: "exec_command", Input: json.RawMessage(`{}`)}}}, m.Namespaced)
	if len(o.Output) != 2 || o.Output[0].Name != "say" || o.Output[0].Namespace != "mcp__echo" || o.Output[1].Name != "exec_command" || o.Output[1].Namespace != "" {
		t.Fatalf("whole reply %+v", o.Output)
	}
}

// A name over 64 characters is cut and stays unique, and still comes back.
func TestFlatNameLong(t *testing.T) {
	a := FlatName("mcp__codex_apps__chatgpt_space", "_get_presentation_import_status_for_this_space")
	b := FlatName("mcp__codex_apps__chatgpt_space", "_get_presentation_import_status_for_this_spaces")
	if len(a) != 64 || len(b) != 64 || a == b {
		t.Fatalf("%q %q", a, b)
	}
	if FlatName("mcp__paddock", "present") != "mcp__paddock__present" {
		t.Fatal(FlatName("mcp__paddock", "present"))
	}
	var r RespRequest
	json.Unmarshal([]byte(`{"model":"m","input":"hi","tool_choice":{"type":"function","namespace":"mcp__paddock","name":"report"},
	 "tools":[{"type":"namespace","name":"mcp__paddock","tools":[{"type":"function","name":"report"}]}]}`), &r)
	m, _ := ResponsesToMessages(r)
	if m.ToolChoice == nil || m.ToolChoice.Name != "mcp__paddock__report" || m.Tools[0].Name != "mcp__paddock__report" {
		t.Fatalf("tool choice %+v tools %+v", m.ToolChoice, m.Tools)
	}
}

func sse(lines ...string) string {
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString("data: " + l + "\n\n")
	}
	return sb.String()
}

// respCalls are the function calls a Responses stream announced, finished,
// and listed in its completed response.
func respCalls(t *testing.T, body string) (added, done, final []RespItem) {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var ev struct {
			Type     string      `json:"type"`
			Item     *RespItem   `json:"item"`
			Response *RespObject `json:"response"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch {
		case ev.Type == "response.output_item.added" && ev.Item != nil && ev.Item.Type == "function_call":
			added = append(added, *ev.Item)
		case ev.Type == "response.output_item.done" && ev.Item != nil && ev.Item.Type == "function_call":
			done = append(done, *ev.Item)
		case ev.Type == "response.completed" && ev.Response != nil:
			for _, it := range ev.Response.Output {
				if it.Type == "function_call" {
					final = append(final, it)
				}
			}
		}
	}
	return
}
