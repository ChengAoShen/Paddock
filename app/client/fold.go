package client

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// conversation folds a session's agentd events into the items, plan,
// files and commands the session page shows.
type conversation struct {
	lastSeq int64
	items   []Item
	tools   map[string]int // toolCallId → index in items
	// subs: a sub-agent's tool call id → when it started; steps: a step's
	// tool call id → its sub-agent's (see subagentTool).
	subs  map[string]time.Time
	steps map[string]string
	perms map[string]int // approval id → index
	// terms are the ACP terminals the agent ran, by id: their output comes
	// in "terminal_output" events, the tool call showing one names it.
	terms    map[string]*termOutput
	plan     []PlanEntry
	commands []Command
	models   []ModelOption
	files    map[string]*ChangedFile
	order    []string
	queue    []QueuedPrompt // messages waiting for their turn
	busy     bool
	status   string
	// thoughtStart is when the open thought began.
	thoughtStart time.Time
	// nextID numbers items; dropped counts those the window let go
	// (window.go). unbounded turns the window off, to replay history.
	nextID    int
	dropped   int
	unbounded bool
}

func newConversation() *conversation {
	return &conversation{tools: map[string]int{}, perms: map[string]int{}, files: map[string]*ChangedFile{},
		subs: map[string]time.Time{}, steps: map[string]string{}, terms: map[string]*termOutput{}}
}

// termOutput is an ACP terminal's output so far and the tool call showing it.
type termOutput struct {
	tool string
	out  string
}

// last returns the last item if it has kind k.
func (c *conversation) last(k string) *Item {
	if n := len(c.items); n > 0 && c.items[n-1].Kind == k {
		return &c.items[n-1]
	}
	return nil
}

func (c *conversation) add(it Item) {
	c.nextID++
	if it.ID == "" {
		it.ID = fmt.Sprintf("i%d", c.nextID)
	}
	c.items = append(c.items, it)
	if !c.unbounded {
		c.trim()
	}
}

// trim keeps the conversation to the in-memory window, moving the
// indexes of tool calls and approvals with it.
func (c *conversation) trim() {
	items, n := trimWindow(c.items)
	if n == 0 {
		return
	}
	c.items, c.dropped = items, c.dropped+n
	for _, m := range []map[string]int{c.tools, c.perms} {
		for k, i := range m {
			if i < n {
				delete(m, k)
			} else {
				m[k] = i - n
			}
		}
	}
}

// window returns a copy of the items in memory, led by a notice for those
// dropped.
func (c *conversation) window() []Item {
	out := make([]Item, 0, len(c.items)+1)
	if c.dropped > 0 && len(c.items) > 0 {
		out = append(out, olderNotice(c.dropped, c.items[0]))
	}
	return append(out, c.items...)
}

// apply folds one event in.
func (c *conversation) apply(e AgentdEvent, attachmentURL func(hash string) string) {
	if e.Seq <= c.lastSeq && e.Seq != 0 {
		return
	}
	c.lastSeq = e.Seq
	switch e.Kind {
	case "prompt":
		var p struct {
			Text   string `json:"text"`
			Images []struct {
				Hash string `json:"hash"`
				Mime string `json:"mime"`
			} `json:"images"`
			Files []string `json:"files"`
		}
		_ = json.Unmarshal(e.Data, &p)
		it := Item{Kind: "user", Time: e.Time, Text: p.Text}
		for _, f := range p.Files {
			it.Files = append(it.Files, filepath.Base(f))
		}
		for _, im := range p.Images {
			it.Images = append(it.Images, Attachment{Hash: im.Hash, Mime: im.Mime, URL: attachmentURL(im.Hash)})
		}
		c.add(it)
		c.busy = true
	case "update":
		var n struct {
			Update json.RawMessage `json:"update"`
		}
		_ = json.Unmarshal(e.Data, &n)
		c.update(e.Time, n.Update)
	case "permission":
		var a AgentdApproval
		_ = json.Unmarshal(e.Data, &a)
		c.perms[a.ID] = len(c.items)
		c.add(Item{Kind: "permission", Time: e.Time, Text: a.ToolCall.Title, Approval: a.ID, Tool: toolOf(a.ToolCall)})
	case "resolved":
		var r struct {
			ID      string `json:"id"`
			Outcome string `json:"outcome"`
			Kind    string `json:"kind"`
			Auto    bool   `json:"auto"`
		}
		_ = json.Unmarshal(e.Data, &r)
		if i, ok := c.perms[r.ID]; ok {
			it := &c.items[i]
			it.Approval = ""
			verdict := zh(strings.ReplaceAll(r.Kind, "_", " "))
			if r.Outcome == "cancelled" {
				verdict = zh("cancelled")
			}
			if r.Auto {
				verdict += zh(" (auto)")
			}
			it.Text = strings.TrimSpace(it.Text + " · " + verdict)
		}
	case "turn_end":
		c.busy = false
		var t struct {
			StopReason string `json:"stop_reason"`
			Error      string `json:"error"`
		}
		_ = json.Unmarshal(e.Data, &t)
		if t.Error != "" {
			c.add(Item{Kind: "error", Time: e.Time, Text: t.Error})
		}
	case "checkpoint":
		var cp AgentdCheckpoint
		_ = json.Unmarshal(e.Data, &cp)
		if cp.Commit != "" {
			c.add(Item{Kind: "checkpoint", Time: e.Time, Text: fmt.Sprintf(zh("Checkpoint %d · %s"), cp.N, checkpointText(cp.Message))})
		} else {
			var r struct {
				Restored int `json:"restored"`
			}
			_ = json.Unmarshal(e.Data, &r)
			c.add(Item{Kind: "checkpoint", Time: e.Time, Text: fmt.Sprintf(zh("Restored checkpoint %d"), r.Restored)})
		}
	case "status":
		var s struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(e.Data, &s)
		c.status = s.Status
		if s.Status == "idle" || s.Status == "stopped" || s.Status == "exited" || s.Status == "error" {
			c.busy = false
		}
		if s.Status == "stopped" || s.Status == "exited" || s.Status == "error" {
			c.queue = nil // what waited is gone with the agent
		}
	case "queue":
		var q struct {
			Queue []QueuedPrompt `json:"queue"`
		}
		_ = json.Unmarshal(e.Data, &q)
		c.queue = q.Queue
	case "ready":
		var r struct {
			Models []ModelOption `json:"models"`
		}
		_ = json.Unmarshal(e.Data, &r)
		c.models = r.Models
		c.queue = nil // a restarted agent starts with none
	case "terminal_output":
		var o struct {
			Terminal string `json:"terminal"`
			Output   string `json:"output"`
			Exit     *struct {
				ExitCode *int    `json:"exitCode"`
				Signal   *string `json:"signal"`
			} `json:"exit"`
		}
		_ = json.Unmarshal(e.Data, &o)
		if o.Terminal == "" {
			break
		}
		tm := c.term(o.Terminal)
		tm.out += o.Output
		if x := o.Exit; x != nil && x.ExitCode != nil && *x.ExitCode != 0 {
			tm.out = strings.TrimRight(tm.out, "\n") + fmt.Sprintf("\n[exit code %d]", *x.ExitCode)
		} else if x != nil && x.Signal != nil {
			tm.out = strings.TrimRight(tm.out, "\n") + fmt.Sprintf("\n[%s]", *x.Signal)
		}
		tm.out = capText(tm.out)
		if i, ok := c.tools[tm.tool]; ok && c.items[i].Tool != nil {
			c.items[i].Tool.Output = tm.out
		}
	case "error", "notice":
		var m struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(e.Data, &m)
		c.add(Item{Kind: e.Kind, Time: e.Time, Text: m.Message})
	}
}

func (c *conversation) update(t time.Time, raw json.RawMessage) {
	var head struct {
		Kind    string `json:"sessionUpdate"`
		Content struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Entries  []PlanEntry `json:"entries"`
		Commands []Command   `json:"availableCommands"`
		Title    string      `json:"title"`
		Session  string      `json:"sessionId"`
	}
	_ = json.Unmarshal(raw, &head)
	switch head.Kind {
	case "agent_message_chunk":
		if it := c.last("agent"); it != nil {
			it.Text = capText(it.Text + head.Content.Text)
		} else {
			c.add(Item{Kind: "agent", Time: t, Text: head.Content.Text})
		}
	case "agent_thought_chunk":
		if it := c.last("thought"); it != nil {
			it.Text = capText(it.Text + head.Content.Text)
			it.Duration = t.Sub(c.thoughtStart).Seconds()
		} else {
			c.thoughtStart = t
			c.add(Item{Kind: "thought", Time: t, Text: head.Content.Text})
		}
	case "user_message_chunk":
		if it := c.last("user"); it != nil {
			it.Text = capText(it.Text + head.Content.Text)
		} else {
			c.add(Item{Kind: "user", Time: t, Text: head.Content.Text})
		}
	case "tool_call", "tool_call_update":
		var tc AgentdToolCall
		_ = json.Unmarshal(raw, &tc)
		if c.subagentTool(t, tc) {
			c.noteFiles(tc)
			break
		}
		tool := toolOf(tc)
		if tool.term != "" {
			// The terminal's output is the call's, whichever came first.
			tm := c.term(tool.term)
			tm.tool = tc.ToolCallID
			if tm.out != "" {
				tool.Output, tool.more = tm.out, false
			}
		}
		if i, ok := c.tools[tc.ToolCallID]; ok {
			it := &c.items[i]
			mergeTool(it.Tool, tool)
			// A call's time is its start; its update that finishes it ends it.
			if (tc.Status == "completed" || tc.Status == "failed") && !t.IsZero() && !it.Time.IsZero() && t.After(it.Time) {
				it.Duration = t.Sub(it.Time).Seconds()
			}
		} else {
			c.tools[tc.ToolCallID] = len(c.items)
			c.add(Item{Kind: "tool", Time: t, Tool: tool})
		}
		c.noteFiles(tc)
	case "plan":
		c.plan = head.Entries
	case "available_commands_update":
		c.commands = head.Commands
	case "subagent_update":
		c.add(Item{Kind: "subagent", Time: t, Sub: &SubAgentRef{SessionID: head.Session, Name: head.Title, Status: StatusRunning}})
	}
}

// term is the output kept for an ACP terminal.
func (c *conversation) term(id string) *termOutput {
	tm := c.terms[id]
	if tm == nil {
		if len(c.terms) >= 64 {
			clear(c.terms) // old terminals' output is in their tool calls
		}
		tm = &termOutput{}
		c.terms[id] = tm
	}
	return tm
}

// toolOf converts an ACP tool call. Text marked as more output
// (_meta.paddock.append) is to add to the call's (mergeTool); a terminal
// in the content is named, for its output to be shown (conversation.term).
func toolOf(tc AgentdToolCall) *ToolCall {
	t := &ToolCall{ID: tc.ToolCallID, Title: tc.Title, Kind: tc.Kind, Status: tc.Status, more: tc.Meta.Paddock.Append}
	for _, l := range tc.Locations {
		t.Locations = append(t.Locations, l.Path)
	}
	if len(tc.RawInput) > 0 && string(tc.RawInput) != "null" {
		t.Input = compactJSON(tc.RawInput)
	}
	if len(tc.RawOutput) > 0 && string(tc.RawOutput) != "null" {
		t.Output = compactJSON(tc.RawOutput)
	}
	for _, raw := range tc.Content {
		var c struct {
			Type     string `json:"type"`
			Path     string `json:"path"`
			OldText  string `json:"oldText"`
			NewText  string `json:"newText"`
			Terminal string `json:"terminalId"`
			Content  struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		_ = json.Unmarshal(raw, &c)
		switch c.Type {
		case "diff":
			t.Diff += UnifiedDiff(c.Path, c.OldText, c.NewText)
		case "terminal":
			t.term = c.Terminal
		case "content":
			if c.Content.Text != "" {
				if t.Output != "" && !t.more {
					t.Output += "\n"
				}
				t.Output += c.Content.Text
			}
		}
	}
	return t
}

func mergeTool(dst, src *ToolCall) {
	if src.Title != "" {
		dst.Title = src.Title
	}
	if src.Kind != "" {
		dst.Kind = src.Kind
	}
	if src.Status != "" {
		dst.Status = src.Status
	}
	if src.Input != "" {
		dst.Input = src.Input
	}
	if src.Output != "" {
		if src.more {
			dst.Output = capText(dst.Output + src.Output)
		} else {
			dst.Output = src.Output
		}
	}
	if src.term != "" {
		dst.term = src.term
	}
	if src.Diff != "" {
		dst.Diff = src.Diff
	}
	if len(src.Locations) > 0 {
		dst.Locations = src.Locations
	}
}

func (c *conversation) noteFiles(tc AgentdToolCall) {
	for _, raw := range tc.Content {
		var d struct {
			Type    string  `json:"type"`
			Path    string  `json:"path"`
			OldText *string `json:"oldText"`
			NewText string  `json:"newText"`
		}
		if json.Unmarshal(raw, &d) != nil || d.Type != "diff" || d.Path == "" {
			continue
		}
		f, ok := c.files[d.Path]
		if !ok {
			f = &ChangedFile{Path: d.Path, Status: "modified"}
			c.files[d.Path] = f
			c.order = append(c.order, d.Path)
		}
		old := ""
		if d.OldText == nil || *d.OldText == "" {
			f.Status = "added"
		} else {
			old = *d.OldText
		}
		add, del := lineDelta(old, d.NewText)
		f.Added += add
		f.Removed += del
	}
}

func (c *conversation) changedFiles() []ChangedFile {
	out := make([]ChangedFile, 0, len(c.order))
	for _, p := range c.order {
		out = append(out, *c.files[p])
	}
	return out
}

func compactJSON(b json.RawMessage) string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return string(b)
	}
	// A command's argv or a single command string reads better plain.
	if m, ok := v.(map[string]any); ok {
		if cmd, ok := m["command"]; ok {
			switch x := cmd.(type) {
			case string:
				return x
			case []any:
				parts := make([]string, 0, len(x))
				for _, p := range x {
					parts = append(parts, fmt.Sprint(p))
				}
				return strings.Join(parts, " ")
			}
		}
	}
	out, _ := json.MarshalIndent(v, "", "  ")
	return string(out)
}

// lineDelta counts lines added and removed between two texts, by a
// simple multiset comparison (enough for a summary).
func lineDelta(old, new string) (added, removed int) {
	count := map[string]int{}
	if old != "" {
		for _, l := range strings.Split(old, "\n") {
			count[l]++
		}
	}
	for _, l := range strings.Split(new, "\n") {
		if count[l] > 0 {
			count[l]--
		} else {
			added++
		}
	}
	for _, n := range count {
		removed += n
	}
	return
}

// UnifiedDiff renders a whole-file replacement as a unified diff with
// common prefix and suffix lines as context.
func UnifiedDiff(path, old, new string) string {
	a, b := splitLines(old), splitLines(new)
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ctx := 3
	start := max(pre-ctx, 0)
	endA, endB := min(len(a)-suf+ctx, len(a)), min(len(b)-suf+ctx, len(b))
	var sb strings.Builder
	from := "a/" + path
	if old == "" {
		from = "/dev/null"
	}
	fmt.Fprintf(&sb, "--- %s\n+++ b/%s\n@@ -%d,%d +%d,%d @@\n", from, path, start+1, endA-start, start+1, endB-start)
	for i := start; i < pre; i++ {
		sb.WriteString(" " + a[i] + "\n")
	}
	for i := pre; i < len(a)-suf; i++ {
		sb.WriteString("-" + a[i] + "\n")
	}
	for i := pre; i < len(b)-suf; i++ {
		sb.WriteString("+" + b[i] + "\n")
	}
	for i := len(a) - suf; i < endA; i++ {
		sb.WriteString(" " + a[i] + "\n")
	}
	return sb.String()
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// checkpointText is agentd's checkpoint message in the pages' language:
// "before turn N: <prompt>" is the one it writes itself.
func checkpointText(m string) string {
	var n int
	var rest string
	if k, _ := fmt.Sscanf(m, "before turn %d:", &n); k == 1 {
		if i := strings.Index(m, ":"); i >= 0 {
			rest = strings.TrimSpace(m[i+1:])
		}
		s := fmt.Sprintf(zh("before turn %d"), n)
		if rest != "" {
			s += zh(": ") + rest
		}
		return s
	}
	return zh(m)
}

// subagentTool folds the tool calls of a sub-agent that runs inside the
// session (Claude Code's Task/Agent tool, marked in _meta.claudeCode): the
// call itself becomes a sub-agent item, and the calls it makes become its
// steps instead of items of the conversation. It reports whether tc was
// taken.
func (c *conversation) subagentTool(t time.Time, tc AgentdToolCall) bool {
	cc := tc.Meta.ClaudeCode
	id := tc.ToolCallID
	if parent := cc.Parent; parent != "" || c.steps[id] != "" {
		if parent == "" {
			parent = c.steps[id]
		}
		i, ok := c.tools[parent]
		if !ok || c.items[i].Sub == nil {
			return parent != "" && c.subs[parent] != (time.Time{}) // its card left the window
		}
		sub := c.items[i].Sub
		step := toolOf(tc)
		if c.steps[id] == "" {
			c.steps[id] = parent
			sub.Steps = append(sub.Steps, step)
			sub.Tools++
			if len(sub.Steps) > maxSteps {
				sub.Steps = sub.Steps[len(sub.Steps)-maxSteps:]
			}
		} else {
			for _, s := range sub.Steps {
				if s.ID == id {
					mergeTool(s, step)
				}
			}
		}
		return true
	}
	if _, ok := c.subs[id]; !ok && cc.ToolName != "Task" && cc.ToolName != "Agent" {
		return false
	}
	var in struct {
		Type        string `json:"subagent_type"`
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
	}
	_ = json.Unmarshal(tc.RawInput, &in)
	i, ok := c.tools[id]
	if !ok {
		if _, seen := c.subs[id]; seen {
			return true // its card left the window
		}
		c.subs[id] = t
		c.tools[id] = len(c.items)
		c.add(Item{Kind: "subagent", Time: t, Sub: &SubAgentRef{Name: "Sub-agent", Status: StatusRunning}})
		i, ok = c.tools[id]
		if !ok {
			return true
		}
	}
	sub := c.items[i].Sub
	if in.Type != "" {
		sub.Name = in.Type
	}
	if task := firstNonEmpty(in.Description, tc.Title); task != "" && task != "Task" {
		sub.Task = task
	}
	switch tc.Status {
	case "completed", "failed":
		sub.Status = StatusDone
		if tc.Status == "failed" {
			sub.Status = StatusError
		}
		sub.Duration = t.Sub(c.subs[id]).Seconds()
		if out := toolOf(tc).Output; out != "" {
			sub.Summary = capRunes(strings.TrimSpace(out), 280)
		}
	}
	return true
}

// maxSteps is how many steps a sub-agent item keeps.
const maxSteps = 200

func capRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}
