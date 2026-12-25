package claudebridge

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/claudetui"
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
	tools := []translate.Tool{{Name: "Read", Description: "Reads a file", InputSchema: json.RawMessage(`{"type":"object","properties":{"file_path":{"type":"string"}}}`)},
		{Name: "Bash", Description: "Runs a command", InputSchema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"}}}`)}, echoTool}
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
	if n, _ := strconv.Atoi(os.Getenv("PADDOCK_SMOKE_MANY")); n > 0 {
		// as many tools as a big agent offers: Claude Code defers them, and
		// its model loads one with ToolSearch before it calls it
		for i := 0; i < n; i++ {
			tools = append(tools, translate.Tool{Name: fmt.Sprintf("extra_%d", i), Description: strings.Repeat("An extra tool that does a thing. ", 60),
				InputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}}}`)})
		}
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
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_TELEMETRY=1", "DISABLE_ERROR_REPORTING=1",
		// nothing but the stand-in is reached: anything else goes to a proxy that isn't there
		"HTTPS_PROXY=http://127.0.0.1:9", "HTTP_PROXY=http://127.0.0.1:9", "https_proxy=http://127.0.0.1:9", "http_proxy=http://127.0.0.1:9",
		"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost"}})
	logs := logTo(b)
	b.opt.Log = slog.New(slog.NewTextHandler(io.MultiWriter(logs, apiLog{api}), &slog.HandlerOptions{Level: slog.LevelDebug,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		}}))
	stopWatch := watchRows(api, filepath.Join(cfg, "projects"))
	defer stopWatch()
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
			req := translate.MsgRequest{Model: envOr("PADDOCK_SMOKE_MODEL", "claude-haiku-5-5"), System: translate.SystemPrompt{{Type: "text", Text: "You are terse."}}, Tools: tools,
				Messages: []translate.Message{{Role: "user", Content: text("case " + scenario + " " + randomToken()[:6])}}}
			if strings.Contains(scenario, "IMAGE") {
				// an 8x8 red PNG, pasted into the interactive mode as its file's path
				req.Messages[0].Content = append(req.Messages[0].Content, translate.Block{Type: "image", Source: &translate.ImageSource{Type: "base64", MediaType: "image/png",
					Data: redPNG}})
			}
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
				t.Logf("round %d: stop %s, %d blocks, %d calls, said %q", round, stop, len(blocks), len(results), replyText(blocks))
				if stop != translate.StopToolUse {
					if !strings.Contains(body, "all done") {
						t.Fatalf("round %d ended without the last answer: %s", round, body)
					}
					if strings.Contains(scenario, "STEER") {
						api.checkSteered(t, strings.Contains(scenario, "PICTURE"))
					}
					return
				}
				if len(results) == 0 {
					t.Fatalf("round %d stopped for tool_use with no call: %s", round, body)
				}
				if d, _ := time.ParseDuration(os.Getenv("PADDOCK_SMOKE_ANSWER")); d > 0 {
					time.Sleep(d) // the agent runs its tools a while, as a real one does
				}
				if strings.Contains(scenario, "STEER") {
					// two messages sent while the agent worked, as Claude Code tells them
					for _, words := range []string{"STEERED one: 官网的也需要更新", "STEERED two\n\nof two paragraphs"} {
						results = append(results, translate.Block{Type: "text", Text: "The user sent a new message while you were working:\n" + words +
							"\n\nThis is how Claude Code surfaces messages the user sends mid-turn — within the running turn."})
					}
					if strings.Contains(scenario, "PICTURE") {
						results = append(results, translate.Block{Type: "image", Source: &translate.ImageSource{Type: "base64", MediaType: "image/png", Data: redPNG}})
					}
				}
				req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: blocks},
					translate.Message{Role: "user", Content: results})
			}
			t.Fatal("too many rounds")
		})
	}
}

// redPNG is an 8x8 red PNG.
const redPNG = "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"

// checkSteered checks how the last request told the model what the user
// said while the agent worked: as the user's words, in no tool's result.
func (a *fakeAPI) checkSteered(t *testing.T, picture bool) {
	a.mu.Lock()
	raw := a.last
	a.mu.Unlock()
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(raw, &req)
	said, inResult, images := 0, 0, 0
	for _, m := range req.Messages {
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		var each []json.RawMessage
		if json.Unmarshal(m.Content, &blocks) != nil || json.Unmarshal(m.Content, &each) != nil {
			blocks, each = append(blocks[:0], struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{"text", string(m.Content)}), []json.RawMessage{m.Content}
		}
		for i, blk := range blocks {
			switch {
			case blk.Type == "tool_result":
				inResult += strings.Count(string(each[i]), "STEERED")
			case blk.Type == "image" && m.Role != "assistant":
				images++
			case m.Role != "assistant" && strings.Contains(blk.Text, "STEERED"):
				said += strings.Count(blk.Text, "STEERED")
				t.Logf("%s: %q", m.Role, blk.Text)
			}
		}
	}
	if said != 2 || inResult != 0 || picture && images != 1 {
		t.Errorf("the user's words: %d as the user's, %d in a tool's result, %d images", said, inResult, images)
	}
}

// apiLog puts the bridge's log beside the stand-in's, on its clock.
type apiLog struct{ a *fakeAPI }

func (l apiLog) Write(p []byte) (int, error) {
	l.a.logf("bridge: %s", strings.TrimSpace(string(p)))
	return len(p), nil
}

// watchRows logs each transcript row as it is written, timed as the
// stand-in's lines are, to see when Claude Code writes what.
func watchRows(a *fakeAPI, projects string) func() {
	done := make(chan struct{})
	go func() {
		seen := map[string]int64{}
		for {
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
			files, _ := filepath.Glob(filepath.Join(projects, "*", "*.jsonl"))
			for _, f := range files {
				b, err := os.ReadFile(f)
				if err != nil || int64(len(b)) <= seen[f] {
					continue
				}
				chunk := b[seen[f]:]
				end := strings.LastIndexByte(string(chunk), '\n')
				if end < 0 {
					continue
				}
				seen[f] += int64(end + 1)
				for _, line := range strings.Split(string(chunk[:end]), "\n") {
					var row struct {
						Type    string `json:"type"`
						Subtype string `json:"subtype"`
						Message struct {
							ID         string          `json:"id"`
							StopReason *string         `json:"stop_reason"`
							Content    json.RawMessage `json:"content"`
						} `json:"message"`
					}
					_ = json.Unmarshal([]byte(line), &row)
					c := string(row.Message.Content)
					if len(c) > 140 {
						c = c[:140]
					}
					stop := "-"
					if row.Message.StopReason != nil {
						stop = *row.Message.StopReason
					}
					a.logf("row %s %s %s stop=%s %s", row.Type, row.Subtype, row.Message.ID, stop, c)
				}
			}
		}
	}()
	return func() { close(done) }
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
		t.Logf("screen:\n%s", p.T.Now())
		if f, err := os.Open(claudetui.Transcript(p.projects, p.sid)); err == nil {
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
	last  []byte // the last request offering the agent's tools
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
			Name  string `json:"name"`
			Defer bool   `json:"defer_loading"`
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
	if strings.Contains(string(raw), "case ") {
		a.last = raw
	}
	a.mu.Unlock()
	if dir := os.Getenv("PADDOCK_SMOKE_DUMP"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("api-%d.json", n)), raw, 0o600)
	}
	var mine, deferred []string
	search := ""
	for _, tl := range req.Tools {
		switch {
		case strings.HasPrefix(tl.Name, mcpPrefix) && tl.Defer:
			deferred = append(deferred, tl.Name)
		case strings.HasPrefix(tl.Name, mcpPrefix):
			mine = append(mine, tl.Name)
		case tl.Name == "ToolSearch":
			search = tl.Name
		}
	}
	all := ""
	for _, m := range req.Messages {
		all += string(m.Content)
	}
	// Claude Code's own ToolSearch calls aren't rounds of the agent's
	rounds := strings.Count(all, `"tool_result"`) - strings.Count(all, `"name":"ToolSearch"`)
	if strings.Contains(all, `"tool_reference"`) {
		mine = append(mine, deferred...) // loaded
	} else if len(mine) == 0 && len(deferred) > 0 && search != "" && strings.Contains(all, "case ") {
		// the agent's tools are deferred: the model loads the one it wants first
		a.logf("request %d: %d deferred tools, loading one with ToolSearch", n, len(deferred))
		writeMessage(w, req.Stream, req.Model, fmt.Sprintf("msg_fake%d", n), "tool_use", []map[string]any{{"type": "tool_use", "id": fmt.Sprintf("toolu_search%d", n),
			"name": search, "input": map[string]any{"query": "select:" + mcpPrefix + "Read"}}})
		return
	}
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
		if strings.Contains(scenario, "TEXT") {
			content = append(content, block{"type": "text", "text": "Let me look at that file."})
		}
		want := mcpPrefix + "Read"
		if strings.Contains(scenario, "BASH") {
			want = mcpPrefix + "Bash" // named like Claude Code's own
		}
		name := mine[0]
		for _, m := range mine {
			if m == want {
				name = m
			}
		}
		input := map[string]any{"file_path": "/etc/shells"}
		if strings.Contains(scenario, "LARGE") {
			input["content"] = strings.Repeat("large arguments ", 16<<10) // 256 KB
		}
		content = append(content, block{"type": "tool_use", "id": fmt.Sprintf("toolu_fake%d_a", n), "name": name, "input": input})
		if strings.Contains(scenario, "PARALLEL") {
			content = append(content, block{"type": "tool_use", "id": fmt.Sprintf("toolu_fake%d_b", n), "name": name, "input": map[string]any{"file_path": "/etc/hosts"}})
		}
		stop = "tool_use"
	default:
		content = []block{{"type": "text", "text": "all done"}}
		if strings.Contains(scenario, "IMAGE") {
			// what reached the API: the image itself, as an image block
			content = []block{{"type": "text", "text": fmt.Sprintf("all done, images=%d", strings.Count(string(raw), `"type":"image"`))}}
		}
	}
	a.logf("request %d model=%s stream=%v tools=%d paddock=%d rounds=%d case=%s -> %s", n, req.Model, req.Stream, len(req.Tools), len(mine), rounds, scenario, stop)
	var blocks []map[string]any
	for _, c := range content {
		blocks = append(blocks, c)
	}
	writeMessage(w, req.Stream, req.Model, fmt.Sprintf("msg_fake%d", n), stop, blocks, strings.Contains(scenario, "SLOW"))
}

// writeMessage answers with one message, streamed as Anthropic streams it
// (a call slowly, in parts, when slow).
func writeMessage(w http.ResponseWriter, stream bool, model, id, stop string, content []map[string]any, slow ...bool) {
	usage := map[string]any{"input_tokens": 10, "output_tokens": 5}
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "type": "message", "role": "assistant", "model": model,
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
		"model": model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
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
			if len(slow) > 0 && slow[0] {
				// a call streamed slowly, as a long one is: in parts over 3s
				const parts = 30
				for k := 0; k < parts; k++ {
					piece := string(in[k*len(in)/parts : (k+1)*len(in)/parts])
					send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "input_json_delta", "partial_json": piece}})
					time.Sleep(100 * time.Millisecond)
				}
				send("content_block_stop", map[string]any{"type": "content_block_stop", "index": i})
				continue
			}
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(in)}})
		}
		send("content_block_stop", map[string]any{"type": "content_block_stop", "index": i})
		if d, _ := time.ParseDuration(os.Getenv("PADDOCK_SMOKE_DELAY")); d > 0 {
			// as Anthropic's stream comes: in parts, a while apart
			time.Sleep(d)
		}
		if d, _ := time.ParseDuration(os.Getenv("PADDOCK_SMOKE_GAP")); d > 0 && i < len(content)-1 {
			// a gap between blocks only: the message ends as its last block does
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
