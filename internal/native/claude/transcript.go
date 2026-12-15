package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A sub-agent's transcript. Claude Code keeps the whole conversation of
// each sub-agent it runs (its Task or Agent tool) in a file of its own,
// next to the session's transcript:
//
//	<home>/projects/<project>/<session id>/subagents/agent-<agent id>.jsonl
//	<home>/projects/<project>/<session id>/subagents/agent-<agent id>.meta.json
//
// <project> is the working folder with every character that is not a
// letter or a digit made "-". The meta file names the tool call that
// started the sub-agent (toolUseId). Each line of the transcript is one
// message, as in the session's own transcript: the prompt (a user
// message), the sub-agent's replies (assistant messages with text,
// thinking and tool uses) and its tools' results (user messages with
// tool_result blocks). Seen in Claude Code 2.1.347.
//
// Every account's home shares its projects folder with the default home
// (providers.ShareHistory), so the file is in the default home whatever
// account ran the session.

// SubagentFile is the transcript of the sub-agent that tool call toolUse
// of Claude Code session sid ran, working in cwd, in the first of homes
// that has it; "" when none has.
func SubagentFile(homes []string, cwd, sid, toolUse string) string {
	if sid == "" || toolUse == "" {
		return ""
	}
	for _, h := range homes {
		if h == "" {
			continue
		}
		projects := filepath.Join(h, "projects")
		dirs := []string{filepath.Join(projects, projectDir(cwd), sid, "subagents")}
		if m, _ := filepath.Glob(filepath.Join(projects, "*", sid, "subagents")); len(m) > 0 {
			dirs = append(dirs, m...) // a long folder's name is cut and hashed
		}
		for _, d := range dirs {
			if f := subagentIn(d, toolUse); f != "" {
				return f
			}
		}
	}
	return ""
}

// projectDir is the name Claude Code gives a working folder's projects
// directory.
func projectDir(cwd string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, cwd)
}

// subagentIn is the transcript in a session's subagents folder whose meta
// names toolUse.
func subagentIn(dir, toolUse string) string {
	metas, _ := filepath.Glob(filepath.Join(dir, "agent-*.meta.json"))
	for _, m := range metas {
		b, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		var meta struct {
			ToolUseID string `json:"toolUseId"`
		}
		if json.Unmarshal(b, &meta) != nil || meta.ToolUseID != toolUse {
			continue
		}
		f := strings.TrimSuffix(m, ".meta.json") + ".jsonl"
		if _, err := os.Stat(f); err == nil {
			return f
		}
	}
	return ""
}

// Transcript maps the lines of a transcript to the session updates this
// driver sends for the same messages, so that a sub-agent's conversation
// reads as any conversation does (titles, kinds, diffs, results).
type Transcript struct {
	s   *session
	out []json.RawMessage
}

// NewTranscript reads a transcript of a conversation that worked in cwd
// (its paths show relative to it).
func NewTranscript(cwd string) *Transcript {
	t := &Transcript{}
	a := &agent{sink: func(u any) {
		if b, err := json.Marshal(u); err == nil {
			t.out = append(t.out, b)
		}
	}}
	t.s = newSession(a, "transcript", cwd, nil)
	return t
}

// TranscriptEntry is what one line of a transcript says: a prompt (the
// text of a message to the agent), or session updates (its replies,
// thoughts, tool calls and their results), at Time.
type TranscriptEntry struct {
	Time    time.Time
	Prompt  string
	Updates []json.RawMessage
}

// Line maps one line of the transcript; the zero entry for a line that
// says nothing to show (attachments, system lines, a broken line).
func (t *Transcript) Line(b []byte) TranscriptEntry {
	var l struct {
		Type      string          `json:"type"`
		Timestamp time.Time       `json:"timestamp"`
		IsMeta    bool            `json:"isMeta"`
		Message   json.RawMessage `json:"message"`
	}
	if json.Unmarshal(b, &l) != nil || l.IsMeta {
		return TranscriptEntry{}
	}
	e := TranscriptEntry{Time: l.Timestamp}
	switch l.Type {
	case "user":
		var m struct {
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(l.Message, &m) != nil {
			return TranscriptEntry{}
		}
		var text string
		if json.Unmarshal(m.Content, &text) == nil {
			e.Prompt = strings.TrimSpace(text)
			return e
		}
		var blocks []block
		_ = json.Unmarshal(m.Content, &blocks)
		var parts []string
		for _, bl := range blocks {
			if bl.Type == "text" && strings.TrimSpace(bl.Text) != "" {
				parts = append(parts, bl.Text)
			}
		}
		if len(parts) > 0 {
			e.Prompt = strings.TrimSpace(strings.Join(parts, "\n\n"))
		}
		t.s.user("", l.Message)
	case "assistant":
		t.s.assistant("", l.Message)
	default:
		return TranscriptEntry{}
	}
	e.Updates, t.out = t.out, nil
	return e
}
