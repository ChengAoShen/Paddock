package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// subEvents reads a sub-agent's events until its turn ends.
func subEvents(t *testing.T, ch <-chan Event) []Event {
	t.Helper()
	var out []Event
	timeout := time.After(10 * time.Second)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, e)
			if e.Kind == EventStatus {
				return out
			}
		case <-timeout:
			t.Fatalf("no end; got %d events", len(out))
		}
	}
}

// subLines are a sub-agent's events in short words: "prompt: …",
// "tool: <title>", "result: <id>", "say: …", "think: …", "end: <reason>".
func subLines(evs []Event) []string {
	var out []string
	for _, e := range evs {
		switch e.Kind {
		case EventPrompt:
			var p PromptRecord
			_ = json.Unmarshal(e.Data, &p)
			out = append(out, "prompt: "+p.Text)
		case EventUpdate:
			var n struct {
				Update struct {
					Kind    string `json:"sessionUpdate"`
					ID      string `json:"toolCallId"`
					Title   string `json:"title"`
					Status  string `json:"status"`
					Content json.RawMessage
					Meta    json.RawMessage `json:"_meta"`
				} `json:"update"`
			}
			_ = json.Unmarshal(e.Data, &n)
			u := n.Update
			var text struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(u.Content, &text)
			switch u.Kind {
			case "tool_call":
				line := "tool: " + u.Title
				if strings.Contains(string(u.Meta), "parentToolUseId") {
					line += " (linked)"
				}
				out = append(out, line)
			case "tool_call_update":
				if u.Status == "completed" || u.Status == "failed" {
					out = append(out, "result: "+u.ID)
				}
			case "agent_message_chunk":
				out = append(out, "say: "+text.Text)
			case "agent_thought_chunk":
				out = append(out, "think: "+text.Text)
			}
		case EventTurnEnd:
			var end struct {
				StopReason string `json:"stop_reason"`
				Error      string `json:"error"`
			}
			_ = json.Unmarshal(e.Data, &end)
			out = append(out, "end: "+end.StopReason+end.Error)
		}
	}
	return out
}

// TestSubagentEventsFromStream: a sub-agent of a program that has no file
// of it (the fake, as Codex or Antigravity): its conversation is made from
// its parent's events: its task, its own tool call (no longer linked to
// the parent's call), what it said, its final message and its end. A
// reader going on from the seq it has gets only what follows.
func TestSubagentEventsFromStream(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	script := `mcp [{"subagent": "look around", "inner": "Read notes.md", "says": "looked at notes.md", "result": "notes.md has the plan"}]`
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: script}})
	until(t, m, ch, "", isKind(EventTurnEnd))
	call := ""
	past, _ := m.store.ReadEvents(meta.ID, 0)
	for _, e := range past {
		if e.Kind == EventUpdate && strings.Contains(string(e.Data), `"subagent_type"`) {
			var n struct {
				Update struct {
					ID string `json:"toolCallId"`
				} `json:"update"`
			}
			_ = json.Unmarshal(e.Data, &n)
			call = n.Update.ID
		}
	}
	if call == "" {
		t.Fatal("no sub-agent call in the parent's events")
	}
	id := SubagentID(meta.ID, call)
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sub, backlog, err := m.EventsFrom(sctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	evs := subEvents(t, sub)
	got := strings.Join(subLines(evs), "\n")
	want := strings.Join([]string{
		"prompt: look around",
		"tool: Read notes.md",
		"result: " + call + "-in",
		"say: looked at notes.md",
		"say: notes.md has the plan",
		"end: end_turn",
	}, "\n")
	if got != want {
		t.Fatalf("sub-agent's conversation:\n%s\nwant:\n%s", got, want)
	}
	if backlog != evs[len(evs)-1].Seq {
		t.Fatalf("backlog %d, last seq %d", backlog, evs[len(evs)-1].Seq)
	}
	for i, e := range evs {
		if e.Session != id || e.Seq != int64(i+1) {
			t.Fatalf("event %d: session %q seq %d", i, e.Session, e.Seq)
		}
	}
	// Again from the third: the same events, numbered the same.
	again, _, err := m.EventsFrom(sctx, id, 3)
	if err != nil {
		t.Fatal(err)
	}
	rest := subEvents(t, again)
	if len(rest) != len(evs)-3 || rest[0].Seq != 4 || string(rest[0].Data) != string(evs[3].Data) {
		t.Fatalf("from 3: %d events, first %d", len(rest), rest[0].Seq)
	}
	// Not a sub-agent: an unknown parent.
	if _, _, err := m.EventsFrom(ctx, "nosuch:"+call, 0); err == nil {
		t.Fatal("an unknown parent's sub-agent has events")
	}
}

// claudeFixture puts the recorded sub-agent transcript
// (testdata/subagent) where Claude Code keeps it for session sid working
// in cwd, under a home of its own; it returns the transcript's path.
func claudeFixture(t *testing.T, cwd, sid string) (home, file string) {
	t.Helper()
	home = t.TempDir()
	dir := filepath.Join(home, "projects", strings.NewReplacer("/", "-", ".", "-").Replace(cwd), sid, "subagents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"agent-a1b2c3.jsonl", "agent-a1b2c3.meta.json"} {
		b, err := os.ReadFile(filepath.Join("testdata", "subagent", f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home, filepath.Join(dir, "agent-a1b2c3.jsonl")
}

// parentEvents are a Claude Code parent's events of a Task call: started,
// one of its sub-agent's calls linked to it, and its result (the
// sub-agent's last message, with what Claude Code adds after it).
func parentEvents(call string) []Event {
	ev := func(seq int64, u string) Event {
		return Event{Seq: seq, Time: time.Date(2026, 12, 15, 10, 0, int(seq), 0, time.UTC), Kind: EventUpdate, Data: json.RawMessage(`{"sessionId":"x","update":` + u + `}`)}
	}
	return []Event{
		ev(1, `{"sessionUpdate":"tool_call","toolCallId":"`+call+`","title":"Map the sign-in flow","kind":"think","status":"in_progress","rawInput":{"subagent_type":"Explore","description":"Map the sign-in flow","prompt":"Map the sign-in flow: routes, handlers and tests."},"_meta":{"claudeCode":{"toolName":"Task"}}}`),
		ev(2, `{"sessionUpdate":"tool_call","toolCallId":"toolu_read1","title":"Read internal/auth/handlers.go","kind":"read","status":"in_progress","_meta":{"claudeCode":{"toolName":"Read","parentToolUseId":"`+call+`"}}}`),
		ev(3, `{"sessionUpdate":"tool_call_update","toolCallId":"toolu_read1","status":"completed"}`),
		ev(4, `{"sessionUpdate":"tool_call_update","toolCallId":"`+call+`","status":"completed","content":[{"type":"content","content":{"type":"text","text":"Sign-in goes POST /auth/login → login() → sessions.Create.\n\nagentId: a1b2c3 (for resuming)"}}]}`),
	}
}

// TestSubagentEventsFromClaudeFile: a Claude Code sub-agent's conversation
// is its own transcript file (the whole of it: its prompt, thinking,
// words, tool calls with their results), found by its call in the session's
// subagents folder; the parent's stream only tells it ended. Its final
// message, which it said already, is not told twice.
func TestSubagentEventsFromClaudeFile(t *testing.T) {
	cwd, sid := "/work/proj", "5e55f00d-0000-4000-8000-000000000001"
	home, _ := claudeFixture(t, cwd, sid)
	old := claudeHomes
	claudeHomes = func(Meta) []string { return []string{filepath.Join(t.TempDir(), "other"), home} }
	t.Cleanup(func() { claudeHomes = old })

	f := newSubFeed("p:toolu_task1", "toolu_task1", Meta{ID: "p", Agent: "claude", Dir: cwd, ACPSession: sid})
	for _, e := range parentEvents("toolu_task1") {
		f.parentEvent(e)
	}
	f.parentGone()
	f.step(time.Now(), true)
	evs := f.take()
	if out := os.Getenv("PADDOCK_SUBAGENT_FIXTURE"); out != "" {
		// the app's fold test reads these (app/client/testdata)
		var b strings.Builder
		for _, e := range evs {
			line, _ := json.Marshal(e)
			b.Write(line)
			b.WriteByte('\n')
		}
		if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := strings.Join(subLines(evs), "\n")
	want := strings.Join([]string{
		"prompt: Map the sign-in flow: routes, handlers and tests.",
		"think: Start with the routes.",
		"say: I'll look at the routes first.",
		"tool: Read internal/auth/handlers.go",
		"result: toolu_read1",
		`tool: Search "sessions.Create" in internal`,
		"result: toolu_grep1",
		"say: Sign-in goes POST /auth/login → login() → sessions.Create.",
		"end: end_turn",
	}, "\n")
	if got != want {
		t.Fatalf("from its file:\n%s\nwant:\n%s", got, want)
	}
}

// TestSubagentFileGrows: a running Claude Code sub-agent's file is read
// as it grows, a line at a time once whole; its end comes after the last
// line, when its call ends.
func TestSubagentFileGrows(t *testing.T) {
	cwd, sid := "/work/proj", "5e55f00d-0000-4000-8000-000000000001"
	home, file := claudeFixture(t, cwd, sid)
	old := claudeHomes
	claudeHomes = func(Meta) []string { return []string{home} }
	t.Cleanup(func() { claudeHomes = old })
	// still running: its meta does not say it finished
	meta := strings.TrimSuffix(file, ".jsonl") + ".meta.json"
	mb, _ := os.ReadFile(meta)
	if err := os.WriteFile(meta, []byte(strings.Replace(string(mb), `"finished": true`, `"finished": false`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	whole, _ := os.ReadFile(file)
	lines := strings.SplitAfter(string(whole), "\n")
	// the first three lines, and half of the fourth
	half := lines[3][:len(lines[3])/2]
	if err := os.WriteFile(file, []byte(strings.Join(lines[:3], "")+half), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newSubFeed("p:toolu_task1", "toolu_task1", Meta{ID: "p", Agent: "claude", Dir: cwd, ACPSession: sid})
	evs := parentEvents("toolu_task1")
	f.parentEvent(evs[0])
	f.step(time.Now(), true)
	first := subLines(f.take())
	if strings.Join(first, "\n") != "prompt: Map the sign-in flow: routes, handlers and tests.\nthink: Start with the routes." {
		t.Fatalf("first read: %q", first)
	}
	if err := os.WriteFile(file, whole, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, e := range evs[1:3] {
		f.parentEvent(e) // its stream is not the file's
	}
	f.step(time.Now(), false)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("read between polls: %q", subLines(got))
	}
	f.step(time.Now(), true)
	second := subLines(f.take())
	if len(second) != 6 || second[0] != "say: I'll look at the routes first." || strings.HasPrefix(second[len(second)-1], "end:") {
		t.Fatalf("second read: %q", second)
	}
	f.parentEvent(evs[3])
	f.step(time.Now(), false)
	if end := subLines(f.take()); strings.Join(end, "\n") != "end: end_turn" {
		t.Fatalf("its end: %q", end)
	}
}

// TestSubagentClaudeNoFile: a Claude Code sub-agent whose file is in no
// home is made from its parent's stream once it has ended.
func TestSubagentClaudeNoFile(t *testing.T) {
	old := claudeHomes
	claudeHomes = func(Meta) []string { return []string{t.TempDir()} }
	t.Cleanup(func() { claudeHomes = old })
	f := newSubFeed("p:toolu_task1", "toolu_task1", Meta{ID: "p", Agent: "claude", Dir: "/work/proj", ACPSession: "s"})
	evs := parentEvents("toolu_task1")
	f.parentEvent(evs[0])
	f.step(evs[0].Time.Add(time.Second), true) // the fixture's clock, not today's: within the file wait
	if got := f.take(); len(got) != 0 {
		t.Fatalf("waiting for its file: %q", subLines(got))
	}
	for _, e := range evs[1:] {
		f.parentEvent(e)
	}
	f.step(time.Now(), true)
	got := strings.Join(subLines(f.take()), "\n")
	want := "prompt: Map the sign-in flow: routes, handlers and tests.\ntool: Read internal/auth/handlers.go\nresult: toolu_read1\n" +
		"say: Sign-in goes POST /auth/login → login() → sessions.Create.\nend: end_turn"
	if got != want {
		t.Fatalf("from the stream:\n%s\nwant:\n%s", got, want)
	}
}
