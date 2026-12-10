package claudebridge

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"paddock/internal/claudebridge/fakeclaude"
	"paddock/internal/translate"
)

// sseEvents are a reply's events, each its data as a map.
func sseEvents(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(body, "\n") {
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			var m map[string]any
			if err := json.Unmarshal([]byte(d), &m); err != nil {
				t.Fatalf("bad event %q: %v", d, err)
			}
			out = append(out, m)
		}
	}
	return out
}

// searchRequest is Claude Code's WebSearch request: Anthropic's web search
// tool alone, tool_choice naming it.
func searchRequest(ask string) translate.MsgRequest {
	return translate.MsgRequest{Model: "m",
		System:     translate.SystemPrompt{{Type: "text", Text: "You run a web search for another Claude model. Search once, then reply with a brief summary of the results."}},
		Tools:      []translate.Tool{{Type: "web_search_20250305", Name: "web_search"}},
		ToolChoice: &translate.ToolChoice{Type: "tool", Name: "web_search"},
		Messages:   []translate.Message{{Role: "user", Content: text("Perform a web search for the query: " + ask)}}}
}

// blocks are the reply's content blocks by index, as started, and its
// counts of message_start and message_stop, its stop reason and usage.
type replyShape struct {
	blocks          []map[string]any
	starts, stops   int
	stop            string
	usage           map[string]any
	partial         map[int]string
	indexesInOrder  bool
	textAfterSearch string
}

func shapeOf(t *testing.T, body string) replyShape {
	t.Helper()
	s := replyShape{partial: map[int]string{}, indexesInOrder: true}
	open := -1
	for _, e := range sseEvents(t, body) {
		switch e["type"] {
		case "message_start":
			s.starts++
		case "message_stop":
			s.stops++
		case "message_delta":
			d, _ := e["delta"].(map[string]any)
			s.stop, _ = d["stop_reason"].(string)
			s.usage, _ = e["usage"].(map[string]any)
		case "content_block_start":
			i := int(e["index"].(float64))
			if i != len(s.blocks) || open != -1 {
				s.indexesInOrder = false
			}
			open = i
			s.blocks = append(s.blocks, e["content_block"].(map[string]any))
		case "content_block_delta":
			i := int(e["index"].(float64))
			if i != open {
				s.indexesInOrder = false
			}
			d := e["delta"].(map[string]any)
			if pj, ok := d["partial_json"].(string); ok {
				s.partial[i] += pj
			}
			if tx, ok := d["text"].(string); ok && i > 1 {
				s.textAfterSearch += tx
			}
		case "content_block_stop":
			if int(e["index"].(float64)) != open {
				s.indexesInOrder = false
			}
			open = -1
		}
	}
	return s
}

// Claude Code's WebSearch request through the bridge: the run searches with
// Claude Code's own WebSearch, and the reply is one message with the server
// tool's blocks (the call with its query, the pages found), the words
// before and after, numbered in order, and the usage of both messages the
// run took, with the search counted.
func TestWebSearchServedByTheRunsOwnSearch(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		req := searchRequest("use websearch")
		rep := b.Serve(context.Background(), Turn{Model: "m", Req: req})
		if rep.Status != 200 {
			t.Fatalf("status %d: %s", rep.Status, readAll(t, rep))
		}
		body := readAll(t, rep)
		s := shapeOf(t, body)
		if s.starts != 1 || s.stops != 1 || s.stop != "end_turn" || !s.indexesInOrder {
			t.Fatalf("not one whole message: %+v\n%s", s, body)
		}
		types := []string{}
		for _, bl := range s.blocks {
			types = append(types, bl["type"].(string))
		}
		if strings.Join(types, ",") != "text,server_tool_use,web_search_tool_result,text" {
			t.Fatalf("blocks %v\n%s", types, body)
		}
		use, res := s.blocks[1], s.blocks[2]
		if use["name"] != "web_search" || !strings.HasPrefix(use["id"].(string), "srvtoolu_") || res["tool_use_id"] != use["id"] {
			t.Fatalf("call %v result %v", use, res)
		}
		if s.partial[1] != `{"query":"go version"}` {
			t.Fatalf("the call's input %q", s.partial[1])
		}
		pages, _ := res["content"].([]any)
		if len(pages) != 2 {
			t.Fatalf("pages %v", res["content"])
		}
		p := pages[0].(map[string]any)
		if p["type"] != "web_search_result" || p["url"] != "https://go.dev/dl" || p["title"] != "All releases" {
			t.Fatalf("page %v", p)
		}
		if !strings.Contains(s.textAfterSearch, "Go 1.27") || strings.Contains(body, `"name":"WebSearch"`) {
			t.Fatalf("the run's own call reached the agent, or the answer is missing:\n%s", body)
		}
		st, _ := s.usage["server_tool_use"].(map[string]any)
		if s.usage["input_tokens"] != float64(10) || s.usage["output_tokens"] != float64(10) || st["web_search_requests"] != float64(1) {
			t.Fatalf("usage %v", s.usage)
		}
		billed := rep.Body.(*replyBody).BillingUsage(translate.Usage{})
		if billed.InputTokens != 20 || billed.OutputTokens != 10 {
			t.Fatalf("billing usage = %+v", billed)
		}
	})
}

// A search that fails is told as Anthropic tells it: the call, then a
// web_search_tool_result whose content is the error object.
func TestWebSearchFailureIsAnError(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: searchRequest("use websearch, websearch fails")}))
		s := shapeOf(t, body)
		if len(s.blocks) != 4 || s.blocks[2]["type"] != "web_search_tool_result" || !s.indexesInOrder || s.stops != 1 {
			t.Fatalf("%+v\n%s", s.blocks, body)
		}
		e, _ := s.blocks[2]["content"].(map[string]any)
		if e["type"] != "web_search_tool_result_error" || e["error_code"] != "unavailable" {
			t.Fatalf("result %v", s.blocks[2])
		}
	})
}

// A search asked of a run that could make none (the account's Claude Code
// offered no WebSearch) says so with the error, rather than an answer as
// if it had searched.
func TestForcedSearchWithNoSearchIsAnError(t *testing.T) {
	b := newFakeMode(t, 4, ModePrint, "FAKE_NO_WEBSEARCH=1")
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: searchRequest("use websearch")}))
	s := shapeOf(t, body)
	if len(s.blocks) != 3 || s.blocks[1]["type"] != "server_tool_use" || s.blocks[2]["type"] != "web_search_tool_result" || !s.indexesInOrder {
		t.Fatalf("%+v\n%s", s.blocks, body)
	}
	if e, _ := s.blocks[2]["content"].(map[string]any); e["error_code"] != "unavailable" {
		t.Fatalf("result %v", s.blocks[2])
	}
}

// A run never runs a tool of Claude Code's own that touches the computer:
// the agent's tools are the agent's to run, in its folder, through its
// approvals. Every way a run starts (print, interactive, with web search)
// leaves Bash out; the fake runs it if its flags would let Claude Code.
func TestRunNeverRunsBuiltins(t *testing.T) {
	if fakeclaude.BuiltinOn(toolArgs(false), "Bash") || fakeclaude.BuiltinOn(toolArgs(true), "Bash") ||
		fakeclaude.BuiltinOn(interactiveArgs(append([]string{"-p", "--dangerously-skip-permissions"}, toolArgs(true)...), "sid"), "Bash") {
		t.Fatal("a run's flags let Claude Code run Bash")
	}
	if !fakeclaude.BuiltinOn(toolArgs(true), "WebSearch") || fakeclaude.BuiltinOn(toolArgs(false), "WebSearch") {
		t.Fatal("WebSearch is the web search run's alone")
	}
	if !fakeclaude.BuiltinOn([]string{"-p", "--dangerously-skip-permissions"}, "Bash") || !fakeclaude.BuiltinOn([]string{"--tools", "default"}, "Bash") {
		t.Fatal("the fake's check sees nothing")
	}
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		for _, tools := range [][]translate.Tool{nil, {echoTool}, {echoTool, {Type: "web_search_20250305", Name: "web_search"}}} {
			req := translate.MsgRequest{Model: "m", Tools: tools, Messages: []translate.Message{{Role: "user", Content: text("run ls")}}}
			body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
			if !strings.Contains(body, "bash=false") {
				t.Fatalf("a run could run Bash itself (tools %v): %s", tools, body)
			}
		}
	})
}

// The working directory the agent names is where a -p run works, so its
// model is told the agent's folder, not Paddock's.
func TestClientWorkDir(t *testing.T) {
	dir := t.TempDir()
	m := translate.MsgRequest{Messages: []translate.Message{{Role: "user", Content: text("<system-reminder>\n# Environment\n - Primary working directory: " + dir + "\n - Is a git repository: false\n</system-reminder>\nhi")}}}
	if got := clientWorkDir(m); got != dir {
		t.Fatalf("got %q", got)
	}
	m.System = translate.SystemPrompt{{Type: "text", Text: "<cwd>/no/such/folder</cwd>"}}
	if got := clientWorkDir(m); got != dir {
		t.Fatalf("a folder not here was taken: %q", got)
	}
	if got := clientWorkDir(translate.MsgRequest{Messages: []translate.Message{{Role: "user", Content: text("Working directory: relative/x")}}}); got != "" {
		t.Fatalf("got %q", got)
	}
}
