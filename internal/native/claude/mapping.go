package claude

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/claudetui"
)

// maxOutput caps the tool output text sent in one update.
const maxOutput = 64 << 10

// block is a content block of a Claude message.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
	Source    *struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

// streamEvent maps a partial-message event: text and thinking deltas
// become chunks, and a tool_use block's start announces the tool call.
// Sub-agents' events are left to their consolidated messages.
func (s *session) streamEvent(parent string, raw json.RawMessage) {
	if parent != "" {
		return
	}
	var ev struct {
		Type    string `json:"type"`
		Index   int    `json:"index"`
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
		ContentBlock block `json:"content_block"`
		Delta        struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		} `json:"delta"`
	}
	if json.Unmarshal(raw, &ev) != nil {
		return
	}
	switch ev.Type {
	case "message_start":
		s.mu.Lock()
		s.streamMsg = ev.Message.ID
		s.blocks = map[int]string{}
		s.mu.Unlock()
	case "content_block_start":
		if b := ev.ContentBlock; b.Type == "tool_use" && b.ID != "" {
			s.mu.Lock()
			s.blocks[ev.Index] = b.ID
			s.mu.Unlock()
			s.toolUse("", b.ID, b.Name, nil)
		}
	case "content_block_delta":
		kind, text := "", ""
		switch ev.Delta.Type {
		case "text_delta":
			kind, text = acp.UpdateAgentMessage, ev.Delta.Text
		case "thinking_delta":
			kind, text = acp.UpdateAgentThought, ev.Delta.Thinking
		}
		if kind == "" || text == "" {
			return
		}
		s.mu.Lock()
		s.streamed[s.streamMsg] = true
		s.mu.Unlock()
		s.text(kind, text)
	}
}

// assistant maps a consolidated assistant message: text not already
// streamed, and each tool use with its complete input.
func (s *session) assistant(parent string, raw json.RawMessage) {
	var m struct {
		ID      string  `json:"id"`
		Model   string  `json:"model"`
		Content []block `json:"content"`
		Usage   *struct {
			Input         int64 `json:"input_tokens"`
			Output        int64 `json:"output_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
			CacheCreation int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	s.mu.Lock()
	streamed := s.streamed[m.ID]
	if parent == "" && !streamed && m.ID != "" {
		s.streamMsg = m.ID // its text is told below, as this message's
	}
	if parent == "" && m.Usage != nil && m.Model != "<synthetic>" {
		// A synthetic tool reply may have no usage. Keep the most recent
		// measured context until Claude reports another real request.
		if used := m.Usage.Input + m.Usage.Output + m.Usage.CacheRead + m.Usage.CacheCreation; used > 0 {
			s.used, s.haveUsage = used, true
			if m.Model != "" {
				s.modelID = m.Model
			}
		}
	}
	s.mu.Unlock()
	for _, b := range m.Content {
		switch b.Type {
		case "text":
			if m.Model == "<synthetic>" && strings.Contains(b.Text, claudetui.AskedMark) {
				// the pool's Claude Code asks the person something: Paddock
				// says so beside the conversation and queues the question
				// (agentd claudeask.go); the error's words are no reply
				continue
			}
			if parent != "" {
				s.subagentSays(parent, "message", b.Text)
			} else if !streamed {
				s.text(acp.UpdateAgentMessage, b.Text)
			}
		case "thinking":
			if parent != "" {
				s.subagentSays(parent, "thought", shortThought(b.Thinking))
			} else if !streamed {
				s.text(acp.UpdateAgentThought, b.Thinking)
			}
		case "tool_use":
			s.toolUse(parent, b.ID, b.Name, b.Input)
		}
	}
}

// subagentSays tells what a sub-agent says (field is message or thought)
// as a subagent_update of its tool call, which its card shows as its
// latest message; it is no part of the conversation's own text. Claude
// Code sends it only when asked to forward it (see launch).
func (s *session) subagentSays(parent, field, text string) {
	if text = strings.TrimSpace(text); text != "" {
		s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateSubagent, "toolCallId": parent, field: text})
	}
}

// shortThought is the first lines of a sub-agent's thinking, which a card
// shows as a hint of what it is doing, not as a transcript.
func shortThought(s string) string {
	const max = 240
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max])) + "…"
	}
	return s
}

// user maps a user message: Claude reports tool results this way.
func (s *session) user(parent string, raw json.RawMessage) {
	var m struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	var blocks []block
	if json.Unmarshal(m.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if b.Type == "tool_result" && b.ToolUseID != "" {
			s.toolResult(b)
		}
	}
}

// toolUse records a tool use and reports it: a tool_call when it is new,
// else a tool_call_update with what the complete input adds. input is nil
// while it still streams; once it is complete Claude runs the tool (or
// asks first, see permissionCall), so the call is in progress. TodoWrite
// is reported as the plan.
func (s *session) toolUse(parent, id, name string, input json.RawMessage) {
	s.mu.Lock()
	t := s.tools[id]
	if t == nil {
		t = &toolUse{name: name, parent: parent}
		s.tools[id] = t
	}
	if len(input) > 0 {
		t.input = input
	}
	announced := t.announced
	start := len(input) > 0 && !t.running && !t.asking
	if start {
		t.running = true
	}
	s.mu.Unlock()
	if name == "TodoWrite" {
		if len(input) > 0 && parent == "" {
			s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdatePlan, "entries": planEntries(input)})
		}
		return
	}
	tc := s.describe(id, t)
	if start {
		tc.Status = acp.ToolInProgress
	}
	if !announced {
		s.mu.Lock()
		t.announced = true
		s.mu.Unlock()
		if !start {
			tc.Status = acp.ToolPending
		}
		s.toolUpdate(acp.UpdateToolCall, tc)
		return
	}
	if len(input) > 0 {
		s.toolUpdate(acp.UpdateToolCallUpdate, tc)
	}
}

// toolResult ends a tool call with its result.
func (s *session) toolResult(b block) {
	s.mu.Lock()
	t := s.tools[b.ToolUseID]
	if t != nil {
		t.done = true
	}
	s.mu.Unlock()
	if t != nil && t.name == "TodoWrite" && !t.announced {
		return
	}
	tc := acp.ToolCall{ToolCallID: b.ToolUseID, Status: acp.ToolCompleted}
	if b.IsError {
		tc.Status = acp.ToolFailed
	}
	edit := t != nil && toolKind(t.name) == "edit"
	if !edit || b.IsError {
		tc.Content = resultContent(b.Content)
	}
	s.toolUpdate(acp.UpdateToolCallUpdate, tc)
	if !b.IsError && t != nil && (t.name == "Agent" || t.name == "Task") {
		s.backgroundAgentResult(b.ToolUseID, tc.Content)
	}
}

func (s *session) toolUpdate(kind string, tc acp.ToolCall) {
	s.a.update(s.id, struct {
		SessionUpdate string `json:"sessionUpdate"`
		acp.ToolCall
	}{kind, tc})
}

// describe is the full ACP view of a tool use: title, kind, locations,
// content (diffs for edits), raw input and _meta.claudeCode.
func (s *session) describe(id string, t *toolUse) acp.ToolCall {
	s.mu.Lock()
	name, input, parent := t.name, t.input, t.parent
	s.mu.Unlock()
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	tc := acp.ToolCall{ToolCallID: id, Kind: toolKind(name), Title: s.toolTitle(name, in)}
	if len(input) > 0 {
		tc.RawInput = input
	}
	meta := map[string]any{"toolName": name}
	if parent != "" {
		meta["parentToolUseId"] = parent
	}
	tc.Meta, _ = json.Marshal(map[string]any{"claudeCode": meta})
	str := func(k string) string { v, _ := in[k].(string); return v }
	switch name {
	case "Read":
		if p := str("file_path"); p != "" {
			line := 1
			if off, ok := in["offset"].(float64); ok && off > 1 {
				line = int(off)
			}
			tc.Locations = []acp.ToolCallLocation{{Path: p, Line: &line}}
		}
	case "Edit", "MultiEdit":
		p := str("file_path")
		if p == "" {
			break
		}
		tc.Locations = []acp.ToolCallLocation{{Path: p}}
		edits := []map[string]any{in}
		if name == "MultiEdit" {
			edits = nil
			list, _ := in["edits"].([]any)
			for _, e := range list {
				if m, ok := e.(map[string]any); ok {
					edits = append(edits, m)
				}
			}
		}
		for _, e := range edits {
			old, _ := e["old_string"].(string)
			nw, _ := e["new_string"].(string)
			if old == "" && nw == "" {
				continue
			}
			tc.Content = append(tc.Content, acp.ToolCallContent{Type: "diff", Path: p, OldText: &old, NewText: nw})
		}
	case "Write":
		p := str("file_path")
		if p == "" {
			break
		}
		tc.Locations = []acp.ToolCallLocation{{Path: p}}
		if _, ok := in["content"]; ok {
			d := acp.ToolCallContent{Type: "diff", Path: p, NewText: str("content")}
			// The file as it is before the write, so an overwrite is no creation.
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Size() <= 1<<20 {
				if b, err := os.ReadFile(p); err == nil {
					old := string(b)
					d.OldText = &old
				}
			}
			tc.Content = []acp.ToolCallContent{d}
		}
	case "NotebookEdit":
		if p := str("notebook_path"); p != "" {
			tc.Locations = []acp.ToolCallLocation{{Path: p}}
		}
	case "Glob", "Grep", "LS":
		if p := str("path"); p != "" {
			tc.Locations = []acp.ToolCallLocation{{Path: p}}
		}
	case "ExitPlanMode":
		if plan := str("plan"); plan != "" {
			c := acp.TextBlock(plan)
			tc.Content = []acp.ToolCallContent{{Type: "content", Content: &c}}
		}
	}
	return tc
}

// toolKind is the ACP kind of a Claude Code tool.
func toolKind(name string) string {
	switch name {
	case "Bash", "PowerShell", "BashOutput", "KillShell":
		return "execute"
	case "Read", "LS", "NotebookRead":
		return "read"
	case "Edit", "MultiEdit", "Write", "NotebookEdit":
		return "edit"
	case "Glob", "Grep":
		return "search"
	case "WebFetch", "WebSearch":
		return "fetch"
	case "Task", "Agent", "TodoWrite":
		return "think"
	case "ExitPlanMode", "EnterPlanMode":
		return "switch_mode"
	}
	return "other"
}

// toolTitle is a tool call's title: what it does in the words every
// driver uses for the same action ("Run cmd", "Read x", "Edit x",
// "Search \"q\"", "Fetch url"; an MCP tool is "server: tool"), not
// Claude Code's name for the tool.
func (s *session) toolTitle(name string, in map[string]any) string {
	str := func(k string) string { v, _ := in[k].(string); return v }
	path := func(k string) string { return s.display(str(k)) }
	switch name {
	case "Bash", "PowerShell":
		if c := str("command"); c != "" {
			return "Run " + c
		}
		return "Run command"
	case "BashOutput":
		return "Read command output"
	case "KillShell":
		return "Stop command"
	case "Read":
		if str("file_path") == "" {
			return "Read file"
		}
		t := "Read " + path("file_path")
		off, _ := in["offset"].(float64)
		if lim, _ := in["limit"].(float64); lim > 0 {
			if off < 1 {
				off = 1
			}
			t += fmt.Sprintf(" (%d - %d)", int(off), int(off+lim-1))
		} else if off > 0 {
			t += fmt.Sprintf(" (from line %d)", int(off))
		}
		return t
	case "NotebookRead":
		if p := path("notebook_path"); p != "" {
			return "Read " + p
		}
		return "Read notebook"
	case "Write":
		if p := path("file_path"); p != "" {
			return "Write " + p
		}
		return "Write file"
	case "Edit", "MultiEdit":
		if p := path("file_path"); p != "" {
			return "Edit " + p
		}
		return "Edit file"
	case "NotebookEdit":
		if p := path("notebook_path"); p != "" {
			return "Edit " + p
		}
		return "Edit notebook"
	case "Glob", "Grep":
		t := "Search files"
		if p := str("pattern"); p != "" {
			t = fmt.Sprintf("Search %q", p)
		}
		if p := path("path"); p != "" {
			t += " in " + p
		}
		return t
	case "LS":
		if p := path("path"); p != "" {
			return "List " + p
		}
		return "List files"
	case "WebFetch":
		if u := str("url"); u != "" {
			return "Fetch " + u
		}
		return "Fetch page"
	case "WebSearch":
		if q := str("query"); q != "" {
			return fmt.Sprintf("Search %q", q)
		}
		return "Search the web"
	case "Task", "Agent":
		if d := str("description"); d != "" {
			return d
		}
		return "Task"
	case "TodoWrite":
		return "Update TODOs"
	case "ExitPlanMode":
		return "Ready to code?"
	case "EnterPlanMode":
		return "Enter plan mode"
	case "Skill":
		if sk := str("skill"); sk != "" {
			return "Load skill: " + sk
		}
		return "Load skill"
	}
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if server, tool, ok := strings.Cut(rest, "__"); ok {
			return server + ": " + tool
		}
	}
	if name == "" {
		return "Tool"
	}
	return name
}

// display is path relative to the session directory when inside it.
func (s *session) display(p string) string {
	if p == "" || !filepath.IsAbs(p) {
		return p
	}
	dirs := []string{s.cwd}
	if real, err := filepath.EvalSymlinks(s.cwd); err == nil && real != s.cwd {
		dirs = append(dirs, real) // Claude may report the resolved path
	}
	for _, d := range dirs {
		if rel, err := filepath.Rel(d, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return rel
		}
	}
	return p
}

// resultContent is a tool result's text and images as tool call content.
func resultContent(raw json.RawMessage) []acp.ToolCallContent {
	var out []acp.ToolCallContent
	add := func(c acp.ContentBlock) { out = append(out, acp.ToolCallContent{Type: "content", Content: &c}) }
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if text != "" {
			add(acp.TextBlock(capText(text)))
		}
		return out
	}
	var blocks []block
	_ = json.Unmarshal(raw, &blocks)
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if b.Text != "" {
				add(acp.TextBlock(capText(b.Text)))
			}
		case "image":
			if b.Source != nil && b.Source.Type == "base64" {
				add(acp.ImageBlock(b.Source.Data, b.Source.MediaType))
			}
		}
	}
	return out
}

func capText(s string) string {
	if len(s) <= maxOutput {
		return s
	}
	return s[:maxOutput] + "\n[output truncated]"
}

// planEntries maps TodoWrite's todos to plan entries; an item in progress
// shows its activeForm.
func planEntries(input json.RawMessage) []acp.PlanEntry {
	var in struct {
		Todos []struct {
			Content    string `json:"content"`
			Status     string `json:"status"`
			ActiveForm string `json:"activeForm"`
		} `json:"todos"`
	}
	_ = json.Unmarshal(input, &in)
	out := make([]acp.PlanEntry, 0, len(in.Todos))
	for _, t := range in.Todos {
		c := t.Content
		if t.Status == "in_progress" && t.ActiveForm != "" {
			c = t.ActiveForm
		}
		out = append(out, acp.PlanEntry{Content: c, Status: t.Status, Priority: "medium"})
	}
	return out
}

// claudeContent converts an ACP prompt to the content of a Claude user
// message: text, base64 (or URL) images, embedded resources wrapped in
// <context>, and resource links as @-mentions.
func claudeContent(blocks []acp.ContentBlock) []map[string]any {
	out := []map[string]any{}
	text := func(t string) { out = append(out, map[string]any{"type": "text", "text": t}) }
	image := func(data, mime string) {
		out = append(out, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": mime, "data": data}})
	}
	for _, b := range blocks {
		switch b.Type {
		case acp.BlockText:
			text(b.Text)
		case acp.BlockImage:
			switch {
			case b.Data != "":
				image(b.Data, b.MimeType)
			case strings.HasPrefix(b.URI, "http://") || strings.HasPrefix(b.URI, "https://"):
				out = append(out, map[string]any{"type": "image", "source": map[string]any{"type": "url", "url": b.URI}})
			}
		case acp.BlockResourceLink:
			text(mention(b.URI, b.Name))
		case acp.BlockResource:
			r := b.Resource
			switch {
			case r == nil:
			case r.Text != "":
				text(fmt.Sprintf("%s\n<context ref=%q>\n%s\n</context>", mention(r.URI, ""), r.URI, r.Text))
			case r.Blob != "" && strings.HasPrefix(r.MimeType, "image/"):
				image(r.Blob, r.MimeType)
			default:
				text(mention(r.URI, ""))
			}
		}
	}
	return out
}

// mention is an @-mention of a resource, as Claude Code writes one.
func mention(uri, name string) string {
	if name == "" {
		name = uri
		if u, err := url.Parse(uri); err == nil && u.Scheme == "file" {
			name = filepath.Base(u.Path)
		}
	}
	return fmt.Sprintf("[@%s](%s)", name, uri)
}
