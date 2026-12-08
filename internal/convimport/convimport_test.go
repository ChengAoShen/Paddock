package convimport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/store"
)

// claudeFixture is a Claude Code session: a prompt, an answer in three
// records (thinking, tool call, text after the result), then the prompt
// edited (a branch from the root) with its own answer.
const claudeFixture = `{"type":"permission-mode","permissionMode":"default","sessionId":"s-1"}
{"parentUuid":null,"isSidechain":false,"type":"user","message":{"role":"user","content":"List the files"},"uuid":"u1","timestamp":"2026-12-01T10:00:00.000Z","cwd":"/work/proj","sessionId":"s-1","gitBranch":"main"}
{"parentUuid":"u1","isSidechain":false,"type":"attachment","uuid":"att1","timestamp":"2026-12-01T10:00:00.100Z","sessionId":"s-1"}
{"parentUuid":"att1","isSidechain":false,"message":{"model":"claude-opus-5-5","id":"msg_A","type":"message","role":"assistant","content":[{"type":"thinking","thinking":"","signature":"SIG"}],"usage":{"input_tokens":10,"output_tokens":5}},"type":"assistant","uuid":"a1","timestamp":"2026-12-01T10:00:01.000Z","sessionId":"s-1"}
{"parentUuid":"a1","isSidechain":false,"message":{"model":"claude-opus-5-5","id":"msg_A","type":"message","role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}],"stop_reason":"tool_use","usage":{"input_tokens":10,"output_tokens":5}},"type":"assistant","uuid":"a2","timestamp":"2026-12-01T10:00:02.000Z","sessionId":"s-1"}
{"parentUuid":"a2","isSidechain":false,"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_1","type":"tool_result","content":"a.go\nb.go"}]},"uuid":"r1","timestamp":"2026-12-01T10:00:03.000Z","sessionId":"s-1"}
{"parentUuid":"r1","isSidechain":false,"message":{"model":"claude-opus-5-5","id":"msg_B","type":"message","role":"assistant","content":[{"type":"text","text":"Two files: a.go and b.go."}],"stop_reason":"end_turn","usage":{"input_tokens":20,"output_tokens":7}},"type":"assistant","uuid":"a3","timestamp":"2026-12-01T10:00:04.000Z","sessionId":"s-1"}
{"type":"ai-title","aiTitle":"Listing files","sessionId":"s-1"}
{"parentUuid":"a3","isSidechain":true,"type":"user","message":{"role":"user","content":"sub-agent prompt"},"uuid":"side1","timestamp":"2026-12-01T10:00:05.000Z","sessionId":"s-1"}
{"parentUuid":"a3","isSidechain":false,"isMeta":true,"type":"user","message":{"role":"user","content":"Caveat: local command output"},"uuid":"meta1","timestamp":"2026-12-01T10:00:05.000Z","sessionId":"s-1"}
{"parentUuid":null,"isSidechain":false,"type":"user","message":{"role":"user","content":[{"type":"text","text":"List only Go files"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]},"uuid":"u2","timestamp":"2026-12-01T10:01:00.000Z","sessionId":"s-1"}
{"parentUuid":"u2","isSidechain":false,"message":{"model":"claude-opus-5-5","id":"msg_C","type":"message","role":"assistant","content":[{"type":"text","text":"a.go, b.go"}]},"type":"assistant","uuid":"a4","timestamp":"2026-12-01T10:01:01.000Z","sessionId":"s-1"}
`

func TestReadClaude(t *testing.T) {
	c, err := ReadClaude(strings.NewReader(claudeFixture), "s-1")
	if err != nil {
		t.Fatal(err)
	}
	if c.Title != "Listing files" || c.Dir != "/work/proj" || c.Branch != "main" || c.Model != "claude-opus-5-5" || c.ExternalID != "s-1" {
		t.Fatalf("%+v", c)
	}
	if len(c.Messages) != 4 {
		for _, m := range c.Messages {
			t.Logf("%s %s parent=%s %+v", m.ID, m.Role, m.Parent, m.Content)
		}
		t.Fatalf("%d messages, want 4", len(c.Messages))
	}
	u1, a, u2, a4 := c.Messages[0], c.Messages[1], c.Messages[2], c.Messages[3]
	if u1.Role != "user" || u1.Text() != "List the files" || u1.Parent != "" {
		t.Fatalf("u1 %+v", u1)
	}
	// The whole turn — thinking, call, result, answer — is one message.
	if a.Role != "assistant" || a.Parent != u1.ID || len(a.Content) != 4 || a.Content[0].Signature != "SIG" ||
		a.Content[2].Type != "tool_result" || a.Content[2].Content != "a.go\nb.go" || a.Text() != "Two files: a.go and b.go." {
		t.Fatalf("turn %+v", a)
	}
	if a.InputTokens != 30 || a.OutputTokens != 12 || a.StopReason != "end_turn" {
		t.Fatalf("usage %d/%d %s", a.InputTokens, a.OutputTokens, a.StopReason)
	}
	// The edited prompt is a second root: a branch.
	if u2.Parent != "" || u2.Content[1].Type != "image" || u2.Content[1].Source.Data == "" || a4.Parent != u2.ID {
		t.Fatalf("branch %+v %+v", u2, a4)
	}
	if c.Head != a4.ID {
		t.Fatalf("head %s", c.Head)
	}
	// Deterministic.
	c2, _ := ReadClaude(strings.NewReader(claudeFixture), "s-1")
	if c2.Hash != c.Hash || c2.Messages[1].ID != a.ID {
		t.Fatal("not deterministic")
	}
	c3, _ := ReadClaude(strings.NewReader(claudeFixture+`{"parentUuid":"a4","type":"user","message":{"role":"user","content":"more"},"uuid":"u3","timestamp":"2026-12-01T10:02:00.000Z","sessionId":"s-1"}`+"\n"), "s-1")
	if c3.Hash == c.Hash {
		t.Fatal("hash did not change with the content")
	}
}

func TestClaudeTail(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(claudeFixture), "\n")
	r := NewClaudeReader("s-1")
	var got []store.Message
	for i, l := range lines {
		r.Line([]byte(l))
		if i == 4 { // in the middle of the first answer
			got = append(got, r.Take(false)...)
			if len(got) != 1 || got[0].Role != "user" {
				t.Fatalf("mid-turn take %+v", got)
			}
		}
	}
	got = append(got, r.Take(true)...)
	if len(got) != 4 || len(got[1].Content) != 4 {
		t.Fatalf("tail %d %+v", len(got), got)
	}
	// Records after a Take attach to messages taken before.
	r.Line([]byte(`{"parentUuid":"a4","type":"user","message":{"role":"user","content":"next"},"uuid":"u9","timestamp":"2026-12-01T10:03:00.000Z","sessionId":"s-1"}`))
	more := r.Take(true)
	if len(more) != 1 || more[0].Parent != got[3].ID {
		t.Fatalf("after take %+v", more)
	}
}

const codexFixture = `{"timestamp":"2026-12-02T08:00:00.000Z","type":"session_meta","payload":{"id":"0199-abc","cwd":"/work/cx","git":{"branch":"dev"}}}
{"timestamp":"2026-12-02T08:00:00.100Z","type":"turn_context","payload":{"model":"gpt-6.2","cwd":"/work/cx","summary":"auto"}}
{"timestamp":"2026-12-02T08:00:00.200Z","type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"You are Codex"}]}}
{"timestamp":"2026-12-02T08:00:00.300Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>\n<cwd>/work/cx</cwd>\n</environment_context>"}]}}
{"timestamp":"2026-12-02T08:00:01.000Z","type":"response_item","payload":{"type":"message","id":"msg_u1","role":"user","content":[{"type":"input_text","text":"Run the tests"}]}}
{"timestamp":"2026-12-02T08:00:01.500Z","type":"event_msg","payload":{"type":"user_message","message":"Run the tests"}}
{"timestamp":"2026-12-02T08:00:02.000Z","type":"response_item","payload":{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"Need go test"}],"encrypted_content":"gAAA"}}
{"timestamp":"2026-12-02T08:00:03.000Z","type":"response_item","payload":{"type":"function_call","name":"shell","arguments":"{\"command\":[\"go\",\"test\"]}","call_id":"call_1"}}
{"timestamp":"2026-12-02T08:00:04.000Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_1","output":"{\"output\":\"ok\",\"metadata\":{}}"}}
{"timestamp":"2026-12-02T08:00:04.500Z","type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","input":"*** Begin Patch","call_id":"call_2"}}
{"timestamp":"2026-12-02T08:00:04.600Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_2","output":"Done"}}
{"timestamp":"2026-12-02T08:00:05.000Z","type":"response_item","payload":{"type":"message","id":"msg_a1","role":"assistant","content":[{"type":"output_text","text":"Tests pass."}]}}
{"timestamp":"2026-12-02T08:01:00.000Z","type":"response_item","payload":{"type":"message","id":"msg_u2","role":"user","content":[{"type":"input_text","text":"Thanks"}]}}
`

func TestReadCodex(t *testing.T) {
	c, err := ReadCodex(strings.NewReader(codexFixture), "")
	if err != nil {
		t.Fatal(err)
	}
	if c.ExternalID != "0199-abc" || c.Dir != "/work/cx" || c.Branch != "dev" || c.Model != "gpt-6.2" || c.Title != "Run the tests" {
		t.Fatalf("%+v", c)
	}
	if len(c.Messages) != 3 {
		t.Fatalf("%d messages: %+v", len(c.Messages), c.Messages)
	}
	a := c.Messages[1]
	if a.Role != "assistant" || a.Parent != c.Messages[0].ID || len(a.Content) != 6 || a.Content[0].Type != "reasoning" ||
		a.Content[1].Name != "shell" || string(a.Content[1].Input) != `{"command":["go","test"]}` || a.Content[2].Content != "ok" ||
		string(a.Content[3].Input) != `"*** Begin Patch"` || a.Text() != "Tests pass." || a.Model != "gpt-6.2" {
		t.Fatalf("turn %+v", a)
	}
	if c.Messages[2].Parent != a.ID || c.Head != c.Messages[2].ID {
		t.Fatal("not linear")
	}
}

func TestScanAndReadFiles(t *testing.T) {
	home := t.TempDir()
	l := DefaultLocations(home)
	l.Claude, l.Codex = filepath.Join(home, ".claude"), filepath.Join(home, ".codex")
	cdir := ClaudeProjectDir(l.Claude, "/work/proj.x")
	if filepath.Base(cdir) != "-work-proj-x" {
		t.Fatal(cdir)
	}
	os.MkdirAll(cdir, 0o700)
	os.WriteFile(filepath.Join(cdir, "s-1.jsonl"), []byte(claudeFixture), 0o600)
	os.WriteFile(filepath.Join(cdir, "empty.jsonl"), []byte(`{"type":"permission-mode"}`+"\n"), 0o600)
	xdir := filepath.Join(l.Codex, "sessions", "2026", "12", "02")
	os.MkdirAll(xdir, 0o700)
	os.WriteFile(filepath.Join(xdir, "rollout-2026-12-02T08-00-00-0199-abc.jsonl"), []byte(codexFixture), 0o600)
	os.Chtimes(filepath.Join(cdir, "s-1.jsonl"), time.Now(), time.Now().Add(-time.Hour))

	list, err := Scan(l, nil)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if list[0].Source != Codex || list[1].ID != "claude:s-1" || list[1].Title != "Listing files" || list[1].Dir != "/work/proj" {
		t.Fatalf("%+v", list)
	}
	if only, _ := Scan(l, []string{Codex}); len(only) != 1 {
		t.Fatalf("%+v", only)
	}
	for _, cand := range list {
		convs, err := ReadFile(cand.Path, "")
		if err != nil || len(convs) != 1 || convs[0].Source != cand.Source || convs[0].ExternalID != cand.ExternalID {
			t.Fatalf("%s: %+v %v", cand.Path, convs, err)
		}
	}
}

func TestBundleRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	b := Bundle{Format: BundleFormat, Version: BundleVersion, Exported: now, Root: "s1", Conversations: []BundleConversation{
		{Session: store.Session{ID: "s1", Agent: "claude", Title: "root", Created: now, Updated: now}, Head: "m2",
			Messages: []store.Message{{ID: "m1", Role: "user", Content: []store.Block{{Type: "text", Text: "hi"}}, Created: now},
				{ID: "m2", Parent: "m1", Role: "assistant", Content: []store.Block{{Type: "text", Text: "hello"}}, Created: now},
				{ID: "m3", Parent: "m1", Role: "assistant", Content: []store.Block{{Type: "text", Text: "other branch"}}, Created: now}}},
		{Session: store.Session{ID: "s2", Parent: "s1", Agent: "codex", Created: now}, Messages: []store.Message{{ID: "x", Role: "user", Content: []store.Block{{Type: "text", Text: "child"}}}}},
	}}
	data, _ := json.Marshal(b)
	convs, err := ReadBundle(data)
	if err != nil || len(convs) != 2 {
		t.Fatalf("%+v %v", convs, err)
	}
	c := convs[0]
	if len(c.Messages) != 3 || c.Messages[1].Parent != c.Messages[0].ID || c.Messages[2].Parent != c.Messages[0].ID || c.Head != c.Messages[1].ID || c.Messages[0].ID == "m1" {
		t.Fatalf("%+v", c)
	}
	if convs[1].Parent != "s1" || convs[1].Session.Agent != "codex" {
		t.Fatalf("%+v", convs[1])
	}
	if Detect("x.json", data[:80]) != Paddock {
		t.Fatal("bundle not detected")
	}
	if _, err := ReadBundle([]byte(`{"format":"other"}`)); err == nil {
		t.Fatal("foreign json accepted")
	}
}

func TestGeminiAndOpenCode(t *testing.T) {
	home := t.TempDir()
	l := Locations{Gemini: filepath.Join(home, ".gemini"), OpenCode: filepath.Join(home, "oc")}
	gdir := filepath.Join(l.Gemini, "tmp", "abc", "chats")
	os.MkdirAll(gdir, 0o700)
	os.WriteFile(filepath.Join(gdir, "session-1.json"), []byte(`{"sessionId":"g1","projectHash":"abc","startTime":"2026-12-01T00:00:00Z","lastUpdated":"2026-12-01T00:05:00Z",
		"messages":[{"id":"1","timestamp":"2026-12-01T00:00:00Z","type":"user","content":"explain main.go"},
		{"id":"2","timestamp":"2026-12-01T00:00:05Z","type":"gemini","content":"It starts the server.","model":"gemini-3-pro","thoughts":[{"subject":"Reading","description":"main.go"}],
		 "toolCalls":[{"id":"t1","name":"read_file","args":{"path":"main.go"},"result":"package main","status":"success"}]}]}`), 0o600)
	st := filepath.Join(l.OpenCode, "storage")
	os.MkdirAll(filepath.Join(st, "session", "proj"), 0o700)
	os.MkdirAll(filepath.Join(st, "message", "ses_1"), 0o700)
	os.MkdirAll(filepath.Join(st, "part", "msg_1"), 0o700)
	os.MkdirAll(filepath.Join(st, "part", "msg_2"), 0o700)
	os.WriteFile(filepath.Join(st, "session", "proj", "ses_1.json"), []byte(`{"id":"ses_1","title":"Fix bug","directory":"/work/oc","time":{"created":1796000000000,"updated":1796000100000}}`), 0o600)
	os.WriteFile(filepath.Join(st, "message", "ses_1", "msg_1.json"), []byte(`{"id":"msg_1","role":"user","time":{"created":1796000000000}}`), 0o600)
	os.WriteFile(filepath.Join(st, "message", "ses_1", "msg_2.json"), []byte(`{"id":"msg_2","role":"assistant","modelID":"kimi","time":{"created":1796000001000}}`), 0o600)
	os.WriteFile(filepath.Join(st, "part", "msg_1", "prt_1.json"), []byte(`{"id":"prt_1","type":"text","text":"fix the bug"}`), 0o600)
	os.WriteFile(filepath.Join(st, "part", "msg_2", "prt_2.json"), []byte(`{"id":"prt_2","type":"tool","tool":"edit","callID":"c1","state":{"status":"completed","input":{"file":"a"},"output":"ok"}}`), 0o600)
	os.WriteFile(filepath.Join(st, "part", "msg_2", "prt_3.json"), []byte(`{"id":"prt_3","type":"text","text":"Fixed."}`), 0o600)

	list, _ := Scan(l, nil)
	if len(list) != 2 {
		t.Fatalf("%+v", list)
	}
	for _, cand := range list {
		convs, err := ReadFile(cand.Path, cand.Source)
		if err != nil || len(convs) != 1 || len(convs[0].Messages) != 2 {
			t.Fatalf("%s %+v %v", cand.Source, convs, err)
		}
		a := convs[0].Messages[1]
		switch cand.Source {
		case Gemini:
			if a.Model != "gemini-3-pro" || len(a.Content) != 4 || a.Text() != "It starts the server." {
				t.Fatalf("%+v", a)
			}
		case OpenCode:
			if convs[0].Dir != "/work/oc" || convs[0].Title != "Fix bug" || a.Text() != "Fixed." || len(a.Content) != 3 {
				t.Fatalf("%+v", convs[0])
			}
		}
	}
}

// A forked Codex session (its own session_meta, then its parent's) is
// itself, not its parent a second time; a Claude Code session found in two
// project folders is listed once, the newer file.
func TestScanListsEachOnce(t *testing.T) {
	home := t.TempDir()
	l := DefaultLocations(home)
	l.Claude, l.Codex = filepath.Join(home, ".claude"), filepath.Join(home, ".codex")
	xdir := filepath.Join(l.Codex, "sessions", "2026", "12", "02")
	os.MkdirAll(xdir, 0o700)
	os.WriteFile(filepath.Join(xdir, "rollout-2026-12-02T08-00-00-0199-abc.jsonl"), []byte(codexFixture), 0o600)
	fork := strings.Replace(codexFixture, `"id":"0199-abc"`, `"id":"0199-fork"`, 1)
	fork = strings.SplitN(fork, "\n", 2)[0] + "\n" + codexFixture
	os.WriteFile(filepath.Join(xdir, "rollout-2026-12-02T09-00-00-0199-fork.jsonl"), []byte(fork), 0o600)
	// The list is newest first by the files' times, which two files
	// written one after the other may share: say them.
	older, newer := time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(xdir, "rollout-2026-12-02T08-00-00-0199-abc.jsonl"), older, older)
	os.Chtimes(filepath.Join(xdir, "rollout-2026-12-02T09-00-00-0199-fork.jsonl"), newer, newer)
	for i, dir := range []string{"/work/a", "/work/b"} {
		d := ClaudeProjectDir(l.Claude, dir)
		os.MkdirAll(d, 0o700)
		p := filepath.Join(d, "s-1.jsonl")
		os.WriteFile(p, []byte(claudeFixture), 0o600)
		at := time.Now().Add(time.Duration(i-5) * time.Hour)
		os.Chtimes(p, at, at)
	}
	list, err := Scan(l, nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	if len(list) != 3 || ids[0] != "codex:0199-fork" || ids[1] != "codex:0199-abc" || ids[2] != "claude:s-1" || !strings.Contains(list[2].Path, "-work-b") {
		t.Fatalf("listed %q", ids)
	}
	convs, err := ReadFile(list[0].Path, "")
	if err != nil || len(convs) != 1 || convs[0].ExternalID != "0199-fork" {
		t.Fatalf("the fork read as %+v %v", convs, err)
	}
}
