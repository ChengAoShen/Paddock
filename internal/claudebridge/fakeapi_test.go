package claudebridge

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/translate"
)

// TestRealClaudeFakeAPI drives the machine's real Claude Code, its
// interactive mode, against a stand-in for Anthropic's API on loopback:
// it costs no plan allowance (the run has a config folder of its own and
// a made-up token, and talks to nothing else). The stand-in answers a
// message offering Paddock's tools with calls of them, thinking first when
// the message says THINK, two calls in one message for PARALLEL and a
// second round for TWICE; the test sends the results back as the agent
// does and wants each round's reply in time. PADDOCK_SMOKE=fakeapi runs
// it; PADDOCK_SMOKE_TOOLS names a captured request whose tools are offered.
func TestRealClaudeFakeAPI(t *testing.T) {
	if os.Getenv("PADDOCK_SMOKE") != "fakeapi" {
		t.Skip("set PADDOCK_SMOKE=fakeapi to drive the real claude against a stand-in API")
	}
	needTUI(t)
	tools := []translate.Tool{{Name: "Read", Description: "Reads a file", InputSchema: json.RawMessage(`{"type":"object","properties":{"file_path":{"type":"string"}}}`)}, echoTool}
	if f := os.Getenv("PADDOCK_SMOKE_TOOLS"); f != "" {
		var req translate.MsgRequest
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &req); err != nil {
			t.Fatal(err)
		}
		tools = req.Tools
	}
	api := &fakeAPI{t: t, start: time.Now()}
	srv := httptest.NewServer(api)
	defer srv.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := filepath.Join(home, "cfg")
	_ = os.MkdirAll(cfg, 0o700)
	_ = os.WriteFile(filepath.Join(cfg, ".claude.json"), []byte(`{"hasCompletedOnboarding":true,"theme":"dark","numStartups":3}`), 0o600)
	b := New(Options{Mode: envOr("PADDOCK_SMOKE_MODE", ModeInteractive), Env: []string{"ANTHROPIC_BASE_URL=" + srv.URL, "ANTHROPIC_AUTH_TOKEN=fake-token",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}})
	logs := logTo(b)
	defer func() {
		b.mu.Lock()
		for r := range b.runs {
			r.kill()
		}
		b.mu.Unlock()
		time.Sleep(500 * time.Millisecond)
	}()

	for _, scenario := range strings.Fields(envOr("PADDOCK_SMOKE_CASES", "PLAIN THINK PARALLEL THINK+TWICE")) {
		t.Run(scenario, func(t *testing.T) {
			api.mu.Lock()
			api.t, api.start = t, time.Now()
			api.mu.Unlock()
			req := translate.MsgRequest{Model: "claude-haiku-5-5", System: translate.SystemPrompt{{Type: "text", Text: "You are terse."}}, Tools: tools,
				Messages: []translate.Message{{Role: "user", Content: text("case " + scenario + " " + randomToken()[:6])}}}
			for round := 1; round <= 6; round++ {
				ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
				start := time.Now()
				rep := b.Serve(ctx, Turn{Model: req.Model, Req: req, ConfigDir: cfg})
				body := readAll(t, rep)
				cancel()
				t.Logf("round %d: %d in %s", round, rep.Status, time.Since(start).Round(time.Millisecond))
				blocks, stop := replyBlocks(body)
				if rep.Status != 200 || stop == "" {
					dumpRuns(t, b)
					t.Fatalf("round %d: no whole reply (%d): %s\n%s", round, rep.Status, body, logs.String())
				}
				var results translate.Content
				for _, blk := range blocks {
					if blk.Type == "tool_use" {
						res := translate.Content{{Type: "text", Text: "result of " + blk.ID}}
						results = append(results, translate.Block{Type: "tool_result", ToolUseID: blk.ID, Content: &res})
					}
				}
				t.Logf("round %d: stop %s, %d blocks, %d calls", round, stop, len(blocks), len(results))
				if stop != translate.StopToolUse {
					if !strings.Contains(body, "all done") {
						t.Fatalf("round %d ended without the last answer: %s", round, body)
					}
					return
				}
				if len(results) == 0 {
					t.Fatalf("round %d stopped for tool_use with no call: %s", round, body)
				}
				req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: blocks},
					translate.Message{Role: "user", Content: results})
			}
			t.Fatal("too many rounds")
		})
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// replyBlocks is a reply's content blocks and stop reason, from its events.
func replyBlocks(body string) (translate.Content, string) {
	var blocks translate.Content
	var inputs []strings.Builder
	stop := ""
	for _, line := range strings.Split(body, "\n") {
		d, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var e translate.StreamEvent
		if json.Unmarshal([]byte(d), &e) != nil {
			continue
		}
		switch e.Type {
		case "content_block_start":
			for len(blocks) <= e.Index {
				blocks = append(blocks, translate.Block{})
				inputs = append(inputs, strings.Builder{})
			}
			blocks[e.Index] = *e.ContentBlock
		case "content_block_delta":
			if e.Index < len(blocks) && e.Delta != nil {
				switch e.Delta.Type {
				case "text_delta":
					blocks[e.Index].Text += e.Delta.Text
				case "thinking_delta":
					blocks[e.Index].Thinking += e.Delta.Thinking
				case "signature_delta":
					blocks[e.Index].Signature += e.Delta.Signature
				case "input_json_delta":
					inputs[e.Index].WriteString(e.Delta.PartialJSON)
				}
			}
		case "message_delta":
			if e.Delta != nil && e.Delta.StopReason != "" {
				stop = e.Delta.StopReason
			}
		}
	}
	for i := range blocks {
		if blocks[i].Type == "tool_use" {
			blocks[i].Input = json.RawMessage(inputs[i].String())
			if len(blocks[i].Input) == 0 {
				blocks[i].Input = json.RawMessage("{}")
			}
		}
	}
	return blocks, stop
}

// dumpRuns logs each run's screen and transcript, to see where it stopped.
func dumpRuns(t *testing.T, b *Bridge) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for r := range b.runs {
		p, ok := r.proc.(*tuiProc)
		if !ok {
			continue
		}
		r.mu.Lock()
		t.Logf("run: %d MCP calls waiting, %d tool uses known", len(r.calls), len(r.uses))
		r.mu.Unlock()
		t.Logf("screen:\n%s", p.t.Now())
		if f, err := os.Open(p.transcript()); err == nil {
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 1<<20), 64<<20)
			for sc.Scan() {
				var row struct {
					Type    string `json:"type"`
					Subtype string `json:"subtype"`
					Time    string `json:"timestamp"`
					Message struct {
						ID      string          `json:"id"`
						Content json.RawMessage `json:"content"`
					} `json:"message"`
				}
				_ = json.Unmarshal(sc.Bytes(), &row)
				c := string(row.Message.Content)
				if len(c) > 160 {
					c = c[:160]
				}
				t.Logf("row %s %s %s %s %s", row.Time, row.Type, row.Subtype, row.Message.ID, c)
			}
			f.Close()
		}
	}
}

// fakeAPI is a stand-in for Anthropic's Messages API.
type fakeAPI struct {
	mu    sync.Mutex
	t     *testing.T
	start time.Time
	n     int
}

func (a *fakeAPI) logf(format string, args ...any) {
	a.mu.Lock()
	t, start := a.t, a.start
	a.mu.Unlock()
	t.Logf("api +%s: %s", time.Since(start).Round(time.Millisecond), fmt.Sprintf(format, args...))
}

func (a *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/v1/messages") || r.Method != http.MethodPost {
		a.logf("%s %s: 404", r.Method, r.URL.Path)
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/count_tokens") {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"input_tokens":10}`)
		return
	}
	var req struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
		Tools  []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &req)
	a.mu.Lock()
	a.n++
	n := a.n
	a.mu.Unlock()
	if dir := os.Getenv("PADDOCK_SMOKE_DUMP"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("api-%d.json", n)), raw, 0o600)
	}
	var mine []string
	for _, tl := range req.Tools {
		if strings.HasPrefix(tl.Name, mcpPrefix) {
			mine = append(mine, tl.Name)
		}
	}
	all := ""
	for _, m := range req.Messages {
		all += string(m.Content)
	}
	rounds := strings.Count(all, `"tool_result"`)
	_, scenario, _ := strings.Cut(all, "case ")
	if i := strings.IndexAny(scenario, " \"\\"); i >= 0 {
		scenario = scenario[:i]
	}
	type block map[string]any
	var content []block
	stop := "end_turn"
	switch {
	case len(mine) == 0 || !strings.Contains(all, "case "):
		content = []block{{"type": "text", "text": "ok"}}
	case rounds == 0 || strings.Contains(scenario, "TWICE") && rounds == 1+boolInt(strings.Contains(scenario, "PARALLEL")):
		if strings.Contains(scenario, "THINK") {
			content = append(content, block{"type": "thinking", "thinking": "I should read it.", "signature": "c2lnbmF0dXJl"})
		}
		name := mine[0]
		for _, m := range mine {
			if m == mcpPrefix+"Read" {
				name = m
			}
		}
		content = append(content, block{"type": "tool_use", "id": fmt.Sprintf("toolu_fake%d_a", n), "name": name, "input": map[string]any{"file_path": "/etc/shells"}})
		if strings.Contains(scenario, "PARALLEL") {
			content = append(content, block{"type": "tool_use", "id": fmt.Sprintf("toolu_fake%d_b", n), "name": name, "input": map[string]any{"file_path": "/etc/hosts"}})
		}
		stop = "tool_use"
	default:
		content = []block{{"type": "text", "text": "all done"}}
	}
	a.logf("request %d model=%s stream=%v tools=%d paddock=%d rounds=%d case=%s -> %s", n, req.Model, req.Stream, len(req.Tools), len(mine), rounds, scenario, stop)
	id := fmt.Sprintf("msg_fake%d", n)
	usage := map[string]any{"input_tokens": 10, "output_tokens": 5}
	if !req.Stream {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "type": "message", "role": "assistant", "model": req.Model,
			"content": content, "stop_reason": stop, "stop_sequence": nil, "usage": usage})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fl, _ := w.(http.Flusher)
	send := func(typ string, v any) {
		bs, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, bs)
		if fl != nil {
			fl.Flush()
		}
	}
	send("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": id, "type": "message", "role": "assistant",
		"model": req.Model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
	for i, c := range content {
		switch c["type"] {
		case "text":
			send("content_block_start", map[string]any{"type": "content_block_start", "index": i, "content_block": map[string]any{"type": "text", "text": ""}})
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "text_delta", "text": c["text"]}})
		case "thinking":
			send("content_block_start", map[string]any{"type": "content_block_start", "index": i, "content_block": map[string]any{"type": "thinking", "thinking": "", "signature": ""}})
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "thinking_delta", "thinking": c["thinking"]}})
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "signature_delta", "signature": c["signature"]}})
		case "tool_use":
			send("content_block_start", map[string]any{"type": "content_block_start", "index": i, "content_block": map[string]any{"type": "tool_use", "id": c["id"], "name": c["name"], "input": map[string]any{}}})
			in, _ := json.Marshal(c["input"])
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(in)}})
		}
		send("content_block_stop", map[string]any{"type": "content_block_stop", "index": i})
		if d, _ := time.ParseDuration(os.Getenv("PADDOCK_SMOKE_DELAY")); d > 0 {
			// as Anthropic's stream comes: in parts, a while apart
			time.Sleep(d)
		}
	}
	send("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": usage})
	send("message_stop", map[string]any{"type": "message_stop"})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
