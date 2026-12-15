package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSubagentFile: a sub-agent's transcript is found by the call that
// started it, in its session's subagents folder under the working folder's
// projects directory, or under any project directory with that session
// (a long folder's name is cut).
func TestSubagentFile(t *testing.T) {
	if got := projectDir("/Volumes/Extend1/Projects/Paddock/.paddock/worktrees/36342f2e4719"); got != "-Volumes-Extend1-Projects-Paddock--paddock-worktrees-36342f2e4719" {
		t.Fatalf("projectDir %q", got)
	}
	home := t.TempDir()
	put := func(project, sid, agent, toolUse string) string {
		dir := filepath.Join(home, "projects", project, sid, "subagents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "agent-"+agent+".meta.json"), []byte(`{"toolUseId":"`+toolUse+`","finished":false}`), 0o644)
		f := filepath.Join(dir, "agent-"+agent+".jsonl")
		_ = os.WriteFile(f, []byte("{}\n"), 0o644)
		return f
	}
	a := put("-w-proj", "s1", "aaa", "toolu_1")
	b := put("-w-proj", "s1", "bbb", "toolu_2")
	c := put("-cut-and-hashed-1a2b", "s2", "ccc", "toolu_3")
	homes := []string{filepath.Join(home, "missing"), home}
	for _, tc := range []struct{ sid, call, want string }{{"s1", "toolu_1", a}, {"s1", "toolu_2", b}, {"s2", "toolu_3", c}, {"s1", "toolu_3", ""}, {"", "toolu_1", ""}} {
		if got := SubagentFile(homes, "/w/proj", tc.sid, tc.call); got != tc.want {
			t.Errorf("SubagentFile(%s, %s) = %q, want %q", tc.sid, tc.call, got, tc.want)
		}
	}
}

// TestTranscriptLine: a transcript's lines read as the driver's updates;
// a line of anything else says nothing.
func TestTranscriptLine(t *testing.T) {
	tr := NewTranscript("/w/proj")
	if e := tr.Line([]byte(`{"type":"user","timestamp":"2026-12-15T10:00:00Z","message":{"role":"user","content":"look around"}}`)); e.Prompt != "look around" || e.Time.IsZero() || len(e.Updates) != 0 {
		t.Fatalf("prompt line: %+v", e)
	}
	if e := tr.Line([]byte(`{"type":"attachment","attachment":{}}`)); e.Prompt != "" || len(e.Updates) != 0 {
		t.Fatalf("attachment: %+v", e)
	}
	e := tr.Line([]byte(`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/w/proj/a.go"}}]}}`))
	if len(e.Updates) != 2 {
		t.Fatalf("assistant line: %s", e.Updates)
	}
	if s := string(e.Updates[1]); !contains(s, `"title":"Read a.go"`) || !contains(s, `"status":"in_progress"`) {
		t.Fatalf("tool call: %s", s)
	}
	e = tr.Line([]byte(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"package a"}]}}`))
	if len(e.Updates) != 1 || !contains(string(e.Updates[0]), `"status":"completed"`) || e.Prompt != "" {
		t.Fatalf("result line: %+v", e)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
