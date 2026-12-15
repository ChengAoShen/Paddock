package convfold

import (
	"encoding/json"
	"testing"
	"time"
)

// folder feeds a conversation events, a second apart.
type folder struct {
	c   *conversation
	seq int64
}

func newFolder() *folder { return &folder{c: newConversation()} }

func (f *folder) event(kind string, data any) {
	f.seq++
	d, _ := json.Marshal(data)
	t := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)
	f.c.apply(AgentdEvent{Seq: f.seq, Time: t, Kind: kind, Data: d}, func(h string) string { return "att:" + h })
}

func (f *folder) update(v map[string]any) { f.event("update", map[string]any{"update": v}) }

func textOut(s string) []any {
	return []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": s}}}
}

// Output marked as more adds to a running tool's; the result replaces it.
func TestFoldStreamedOutput(t *testing.T) {
	f := newFolder()
	more := map[string]any{"paddock": map[string]any{"append": true}}
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Run go test ./...", "kind": "execute", "status": "in_progress"})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "content": textOut("ok  a\n"), "_meta": more})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "content": textOut("ok  b\n"), "_meta": more})
	tc := f.c.items[0].Tool
	if tc.Output != "ok  a\nok  b\n" || tc.Status != "in_progress" {
		t.Fatalf("while running: %q, %s", tc.Output, tc.Status)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed", "content": textOut("ok  a\nok  b\nPASS")})
	if tc.Output != "ok  a\nok  b\nPASS" || tc.Status != "completed" {
		t.Fatalf("done: %q, %s", tc.Output, tc.Status)
	}
}

// A tool call that runs an ACP terminal shows the terminal's output,
// whether the output or the call's mention of the terminal comes first.
func TestFoldTerminalOutput(t *testing.T) {
	f := newFolder()
	term := func(id string) []any { return []any{map[string]any{"type": "terminal", "terminalId": id}} }
	zero, two := 0, 2
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "npm test", "kind": "execute", "status": "in_progress", "content": term("term-1")})
	f.event("terminal_output", map[string]any{"terminal": "term-1", "output": "1 passing\n"})
	f.event("terminal_output", map[string]any{"terminal": "term-1", "output": "1 failing\n", "exit": map[string]any{"exitCode": two}})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "failed"})
	if got := f.c.items[0].Tool.Output; got != "1 passing\n1 failing\n[exit code 2]" {
		t.Fatalf("output %q", got)
	}
	f.event("terminal_output", map[string]any{"terminal": "term-2", "output": "early\n", "exit": map[string]any{"exitCode": zero}})
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c2", "title": "ls", "kind": "execute", "status": "completed", "content": term("term-2")})
	if got := f.c.items[1].Tool.Output; got != "early\n" {
		t.Fatalf("output that came first %q", got)
	}
}

func notes(c *conversation) []string {
	var out []string
	for _, it := range c.items {
		if it.Kind == "notice" && it.Note != nil {
			out = append(out, it.Note.Kind+": "+it.Text)
		}
	}
	return out
}

func wantNotes(t *testing.T, c *conversation, want ...string) {
	t.Helper()
	got := notes(c)
	if len(got) != len(want) {
		t.Fatalf("notes %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("notes %q, want %q", got, want)
		}
	}
}

// A compaction is one line: running, then done with its tokens and summary.
func TestFoldCompaction(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "compaction_update", "status": "started"})
	wantNotes(t, f.c, "compaction: Compacting context…")
	f.update(map[string]any{"sessionUpdate": "compaction_summary_chunk", "content": map[string]any{"type": "text", "text": "The user asked "}})
	f.update(map[string]any{"sessionUpdate": "compaction_summary_chunk", "content": map[string]any{"type": "text", "text": "for passkeys."}})
	f.update(map[string]any{"sessionUpdate": "compaction_update", "status": "completed", "tokensBefore": 150000, "tokensAfter": 9000})
	wantNotes(t, f.c, "compaction: Context compacted")
	n := f.c.items[0].Note
	if n.Running || n.Before != 150000 || n.After != 9000 || n.Detail != "The user asked for passkeys." {
		t.Fatalf("note %+v", n)
	}
	// One told only when it is over.
	f.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "On it."}})
	f.update(map[string]any{"sessionUpdate": "compaction_update", "preTokens": 80000})
	wantNotes(t, f.c, "compaction: Context compacted", "compaction: Context compacted")
	if n := f.c.items[2].Note; n.Running || n.Before != 80000 {
		t.Fatalf("second note %+v", n)
	}
}

// The agent's notices are lines; one told again (a retry's next attempt)
// takes the place of the last.
// Paddock's own compaction between turns is one quiet line, not a user
// bubble: "Compacting at 82% of the context", then the compaction, whether
// the agent tells it or not; a compaction that freed nothing says so once.
func TestFoldAutoCompact(t *testing.T) {
	f := newFolder()
	f.event("turn_end", map[string]any{"stop_reason": "end_turn"})
	f.event("notice", map[string]any{"compact": "start", "percent": 82, "command": "compact", "message": "Compacting at 82% of the context"})
	if len(f.c.items) != 1 || f.c.items[0].Kind != "notice" || f.c.items[0].Text != "Compacting at 82% of the context" ||
		!f.c.items[0].Note.Running || f.c.items[0].Note.Percent != 82 {
		t.Fatalf("while it runs: %+v", f.c.items)
	}
	// The agent's own notices join the line.
	f.update(map[string]any{"sessionUpdate": "compaction_update", "status": "started"})
	if len(f.c.items) != 1 || f.c.items[0].Text != "Compacting at 82% of the context" {
		t.Fatalf("the agent's start: %+v", f.c.items)
	}
	f.update(map[string]any{"sessionUpdate": "compaction_update", "status": "completed", "tokensBefore": 164000, "tokensAfter": 12000})
	f.event("notice", map[string]any{"compact": "end", "message": "Context compacted"})
	it := f.c.items[0]
	if len(f.c.items) != 1 || it.Note.Running || it.Text != "Context compacted" || it.Note.Before != 164000 || it.Note.After != 12000 || it.Note.Percent != 82 {
		t.Fatalf("done: %+v %+v", f.c.items, it.Note)
	}
	// An agent that says nothing of it still gets its line closed.
	f.event("notice", map[string]any{"compact": "start", "percent": 90, "message": "Compacting at 90% of the context"})
	f.event("notice", map[string]any{"compact": "end", "message": "Context compacted"})
	f.event("notice", map[string]any{"compact": "failed", "message": "Could not free context"})
	if len(f.c.items) != 3 || f.c.items[1].Note.Running || f.c.items[1].Text != "Context compacted" {
		t.Fatalf("a silent agent: %+v", f.c.items)
	}
	if n := f.c.items[2]; n.Kind != "notice" || n.Text != "Could not free context" || n.Note.Severity != "warning" {
		t.Fatalf("failed: %+v", n)
	}
	for _, it := range f.c.items {
		if it.Kind == "user" {
			t.Error("a user bubble for Paddock's own compaction")
		}
	}
}

func TestFoldDeliverablesSkipsLegacyTurnDiff(t *testing.T) {
	f := newFolder()
	f.event("deliverable", map[string]any{"id": "legacy", "kind": "diff", "url": "diff://s1", "presented": true})
	f.event("deliverable", map[string]any{"id": "patch", "kind": "diff", "path": "/w/fix.patch", "presented": true})
	if items := f.c.items; len(items) != 1 || items[0].Deliverable != "patch" {
		t.Fatalf("items %+v", items)
	}
}

func TestFoldNotices(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "notice", "severity": "warning", "title": "Retrying the request", "description": "attempt 1 of 10"})
	f.update(map[string]any{"sessionUpdate": "notice", "severity": "warning", "title": "Retrying the request", "description": "attempt 2 of 10"})
	f.update(map[string]any{"sessionUpdate": "notice", "severity": "error", "title": "Rate limit reached"})
	wantNotes(t, f.c, "notice: Retrying the request · attempt 2 of 10", "notice: Rate limit reached")
	if n := f.c.items[0].Note; n.Severity != "warning" || n.Title != "Retrying the request" || n.Detail != "attempt 2 of 10" {
		t.Fatalf("note %+v", n)
	}
	// agentd's own notices stay as they were.
	f.event("notice", map[string]string{"message": "checkpoint failed"})
	if it := f.c.items[2]; it.Kind != "notice" || it.Note != nil || it.Text != "checkpoint failed" {
		t.Fatalf("agentd notice %+v", it)
	}
}

// Mode, model and title changes are lines; what only repeats the known
// state is not, and the agent's word for a mode change and Paddock's are
// one line.
func TestFoldModeModelTitle(t *testing.T) {
	f := newFolder()
	model := func(cur string) map[string]any {
		return map[string]any{"sessionUpdate": "config_option_update", "configOptions": []any{map[string]any{
			"id": "model", "category": "model", "type": "select", "currentValue": cur,
			"options": []any{map[string]any{"value": "default", "name": "Default"}, map[string]any{"value": "opus", "name": "Opus"}, map[string]any{"value": "haiku", "name": "Haiku"}}}}}
	}
	f.event("ready", map[string]any{"model": "default", "mode": "default", "models": []any{map[string]any{"value": "default", "name": "Default"}}})
	f.update(map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": "default"})
	f.update(model("default"))
	f.update(map[string]any{"sessionUpdate": "session_info_update", "title": "Passkeys"})
	wantNotes(t, f.c)
	if len(f.c.models) != 3 || f.c.models[1].Name != "Opus" {
		t.Fatalf("models not refreshed: %+v", f.c.models)
	}
	f.update(model("opus"))
	f.update(map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": "acceptEdits"})
	f.event("mode", map[string]any{"permission_mode": "edit", "agent_mode": "acceptEdits", "previous": "ask", "cause": "agent"})
	f.update(map[string]any{"sessionUpdate": "session_info_update", "title": "Passkey sign-in"})
	f.event("mode", map[string]any{"permission_mode": "plan", "agent_mode": "plan", "previous": "edit", "cause": "set"})
	f.update(map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": "plan"})
	wantNotes(t, f.c, "model: Model: Opus", "mode: Mode: edit", "title: Title: Passkey sign-in", "mode: Mode: plan")
}

// Images the agent shows, in a message or a tool's result, are
// attachments named by the hash of their bytes: what agentd keeps them as.
func TestFoldAgentImages(t *testing.T) {
	f := newFolder()
	const hash = "8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4" // sha256("hi")
	img := map[string]any{"type": "image", "data": "aGk=", "mimeType": "image/png"}
	f.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "The chart:"}})
	f.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": img})
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "s1", "title": "browser: screenshot", "kind": "other", "status": "in_progress"})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "s1", "status": "completed",
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "captured"}}, map[string]any{"type": "content", "content": img}}})
	f.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": img})
	if len(f.c.items) != 3 {
		t.Fatalf("items %+v", f.c.items)
	}
	want := Attachment{Hash: hash, Mime: "image/png", URL: "att:" + hash}
	if it := f.c.items[0]; it.Kind != "agent" || it.Text != "The chart:" || len(it.Images) != 1 || it.Images[0] != want {
		t.Errorf("message %+v", it)
	}
	if tc := f.c.items[1].Tool; tc.Output != "captured" || len(tc.Images) != 1 || tc.Images[0] != want {
		t.Errorf("tool %+v", tc)
	}
	// An image alone is a message of its own.
	if it := f.c.items[2]; it.Kind != "agent" || it.Text != "" || len(it.Images) != 1 {
		t.Errorf("image message %+v", it)
	}
}

// Chunks the driver names by message: a message goes on in its own item
// after a steered prompt came in between, and the next one is a new item.
func TestFoldMessagesByID(t *testing.T) {
	f := newFolder()
	chunk := func(id, text string) {
		f.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text},
			"_meta": map[string]any{"paddock": map[string]any{"message": id}}})
	}
	chunk("m1", "1. one\n2. tw")
	f.event("prompt", map[string]any{"text": "and bananas", "steered": true})
	chunk("m1", "o\n3. three")
	chunk("m2", "A second message.")
	chunk("m3", "A third.")
	var got []string
	for _, it := range f.c.items {
		got = append(got, it.Kind+":"+it.Text)
	}
	want := []string{"agent:1. one\n2. two\n3. three", "user:and bananas", "agent:A second message.", "agent:A third."}
	if len(got) != len(want) {
		t.Fatalf("items: %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("item %d: %q, want %q (all: %q)", i, got[i], want[i], got)
		}
	}
	// Chunks without a name fold as before: onto the last agent item.
	f2 := newFolder()
	f2.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "a"}})
	f2.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "b"}})
	if len(f2.c.items) != 1 || f2.c.items[0].Text != "ab" {
		t.Fatalf("unnamed chunks: %+v", f2.c.items)
	}
	// ACP's own messageId (codex-acp) parts two messages the same way:
	// they read "…with exactly hi.I couldn't…" run together.
	f3 := newFolder()
	for _, c := range [][2]string{{"msg_a", "I'll create it."}, {"msg_b", "I couldn't."}} {
		f3.update(map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": c[0], "content": map[string]any{"type": "text", "text": c[1]}})
	}
	if len(f3.c.items) != 2 || f3.c.items[1].Text != "I couldn't." {
		t.Fatalf("messageId chunks: %+v", f3.c.items)
	}
}

// A call of Paddock's own tool that Paddock let run shows as the call
// alone: no line says it was allowed. Any other automatic answer keeps
// its quiet line.
func TestFoldPaddockToolAnswerHidden(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "paddock: list_teammates", "kind": "other", "status": "pending"})
	f.event("permission", map[string]any{"id": "p1", "tool_call": map[string]any{"toolCallId": "c1", "title": "paddock: list_teammates"}})
	f.event("resolved", map[string]any{"id": "p1", "outcome": "selected", "kind": "allow_once", "auto": true, "by": "paddock"})
	f.event("permission", map[string]any{"id": "p2", "tool_call": map[string]any{"toolCallId": "c2", "title": "Read a.go"}})
	f.event("resolved", map[string]any{"id": "p2", "outcome": "selected", "kind": "allow_once", "auto": true, "by": "read_only"})
	var kinds []string
	for _, it := range f.c.window() {
		kinds = append(kinds, it.Kind+":"+it.Text)
	}
	if len(kinds) != 2 || kinds[0] != "tool:" || kinds[1] != "permission:Read a.go · allow once (auto)" {
		t.Fatalf("items %q", kinds)
	}
	if it := f.c.window()[1]; it.Answer != "allow_once" || !it.Quiet {
		t.Errorf("answer %q quiet %v", it.Answer, it.Quiet)
	}
}
