package client

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/subagent"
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
	// msg is the agent's message being written, where the driver names
	// it, and msgItem the item that shows it.
	msg, msgItem string
	// terms are the ACP terminals the agent ran, by id: their output comes
	// in "terminal_output" events, the tool call showing one names it.
	terms    map[string]*termOutput
	plan     []PlanEntry
	commands []Command
	models   []ModelOption
	// options are the agent's config options as last reported and modes
	// its own session modes.
	options []ConfigOption
	modes   []ModeOption
	files   map[string]*ChangedFile
	order   []string
	queue   []QueuedPrompt // messages waiting for their turn
	paused  bool           // the queue waits for the user (a Stop kept it)
	steer   bool           // the agent takes a message for its running turn
	signIn  *SignInHold    // held for the sign-in (an account event), until let go on
	allow   *AllowanceWait // waiting for allowance (an allowance event), until it goes on
	tasks   []BackgroundTask
	goal    *Goal
	busy    bool
	status  string
	// model, agentMode and title are the session's as last told, for a
	// line when one changes; modeAt is the line of the last mode change.
	model     string
	agentMode string
	title     string
	modeAt    string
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

// byID finds one of the latest items by its id (a message still being
// written is never far from the end).
func (c *conversation) byID(id string) *Item {
	if id == "" {
		return nil
	}
	for i := len(c.items) - 1; i >= 0 && i >= len(c.items)-40; i-- {
		if c.items[i].ID == id {
			return &c.items[i]
		}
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
	for _, it := range c.items {
		if it.Kind != hiddenItem {
			out = append(out, it)
		}
	}
	return out
}

// hiddenItem is the kind of an item kept for its place (the indexes into
// the items) but never shown: a permission Paddock granted for one of its
// own tools, whose call shows as itself.
const hiddenItem = "hidden"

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
			Files   []string `json:"files"`
			Steered bool     `json:"steered"`
			Retry   bool     `json:"retry"`
			Origin  string   `json:"origin"`
		}
		_ = json.Unmarshal(e.Data, &p)
		if p.Retry { // sent again after Claude Code refused it unsent: shown already
			c.busy = true
			break
		}
		it := Item{Kind: "user", Time: e.Time, Text: p.Text, Steered: p.Steered, Goal: p.Origin == "goal", Resumed: p.Origin == "allowance"}
		if it.Goal {
			// A round of Paddock's goal: its mark is said by the goal's line.
			it.Text = strings.TrimPrefix(it.Text, "[Paddock goal] ")
		}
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
		c.update(e.Time, n.Update, attachmentURL)
	case "deliverable":
		// A file the session made or a message named: it follows what came
		// before it. Announced twice in a row (new, then named), once shown.
		var d struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		}
		_ = json.Unmarshal(e.Data, &d)
		if d.ID == "" {
			break
		}
		if n := len(c.items); n > 0 && c.items[n-1].Kind == "deliverable" && c.items[n-1].Deliverable == d.ID {
			break
		}
		c.add(Item{Kind: "deliverable", Time: e.Time, Deliverable: d.ID, Text: d.Title})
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
			By      string `json:"by"`
		}
		_ = json.Unmarshal(e.Data, &r)
		if i, ok := c.perms[r.ID]; ok {
			it := &c.items[i]
			it.Approval = ""
			if r.Auto && r.By == "paddock" && r.Outcome == "selected" { // Paddock's own tool: its call says enough
				it.Kind = hiddenItem
				break
			}
			verdict := zh(strings.ReplaceAll(r.Kind, "_", " "))
			if r.Outcome == "cancelled" {
				verdict = zh("cancelled")
			}
			if r.By == "secretary" { // the secretary answered it for the person (secretary.go)
				verdict += zh(" (by Secretary Bot)")
				it.Quiet = r.Outcome != "cancelled"
			} else if r.Auto {
				verdict += zh(" (auto)")
				it.Quiet = r.Outcome != "cancelled"
			}
			it.Text = strings.TrimSpace(it.Text + " · " + verdict)
		}
	case "turn_end":
		c.busy = false
		var t struct {
			StopReason string `json:"stop_reason"`
			Error      string `json:"error"`
			ErrorKind  string `json:"error_kind"`
		}
		_ = json.Unmarshal(e.Data, &t)
		switch {
		case t.ErrorKind == "account_mismatch": // the account event told it, with the ways out
		case t.ErrorKind == "allowance": // the allowance event told it, with when it goes on
		case t.Error != "":
			c.add(Item{Kind: "error", Time: e.Time, Text: t.Error})
		case t.StopReason == "cancelled":
			// Stopped: a quiet line says so (the working line just went).
			c.signIn = nil
			c.add(Item{Kind: "notice", Time: e.Time, Text: zh("Stopped"), Note: &Note{Kind: "stopped", Severity: "info", Title: "Stopped"}})
		default:
			c.signIn = nil // a turn went through
		}
	case "checkpoint":
		var cp AgentdCheckpoint
		_ = json.Unmarshal(e.Data, &cp)
		if cp.Commit != "" {
			c.add(Item{Kind: "checkpoint", Time: e.Time, Text: fmt.Sprintf(zh("Checkpoint %d"), cp.N), Detail: checkpointText(cp.Message)})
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
			c.queue, c.paused = nil, false // what waited is gone with the agent
			c.signIn, c.allow = nil, nil
			c.tasksGone(e.Time)
		}
	case "queue":
		var q struct {
			Queue  []QueuedPrompt `json:"queue"`
			Paused bool           `json:"paused"`
		}
		_ = json.Unmarshal(e.Data, &q)
		c.queue, c.paused = q.Queue, q.Paused && len(q.Queue) > 0
		if !q.Paused && c.signIn != nil {
			c.signIn = nil // let go on (Retry)
		}
	case "allowance":
		c.allowance(e.Time, e.Data)
	case "goal":
		c.goalEvent(e.Data)
	case "account":
		var a struct {
			State     string        `json:"state"`
			Message   string        `json:"message"`
			StartedAs *AgentdSignIn `json:"started_as"`
			Now       *AgentdSignIn `json:"now"`
			Held      bool          `json:"held"`
			Prompt    string        `json:"prompt"`
		}
		_ = json.Unmarshal(e.Data, &a)
		h := &SignInHold{Refused: a.State == "refused", Message: a.Message, StartedAs: a.StartedAs.Name(), Now: a.Now.Name(),
			Held: a.Held, Prompt: a.Prompt}
		c.signIn = h
		n := Note{Kind: "account", Severity: "warning", Title: h.StartedAs, Detail: h.Now}
		text := "Signed in as " + nonEmpty(h.Now, "another account") + "; this conversation began as " + nonEmpty(h.StartedAs, "another account")
		if h.Refused {
			n.Severity, text = "error", nonEmpty(a.Message, "Claude Code sent nothing: this conversation began on another account")
		}
		c.note(e.Time, text, n)
	case "ready":
		var r struct {
			Models []ModelOption `json:"models"`
			Model  string        `json:"model"`
			Mode   string        `json:"mode"`
			Steer  bool          `json:"steer"`
			Modes  *struct {
				Current   string       `json:"currentModeId"`
				Available []ModeOption `json:"availableModes"`
			} `json:"modes"`
			Options []wireOption `json:"configOptions"`
		}
		_ = json.Unmarshal(e.Data, &r)
		c.models, c.steer = r.Models, r.Steer
		c.options = configOptions(r.Options)
		c.queue, c.paused = nil, false // a restarted agent starts with none
		c.tasksGone(e.Time)
		c.model, c.agentMode, c.modes = r.Model, r.Mode, nil
		if r.Modes != nil {
			c.modes, c.agentMode = r.Modes.Available, firstNonEmpty(r.Modes.Current, r.Mode)
		}
	case "config":
		var r struct {
			Options []wireOption `json:"configOptions"`
		}
		if json.Unmarshal(e.Data, &r) == nil && r.Options != nil {
			c.options = configOptions(r.Options)
		}
	case "mode":
		var m struct {
			PermissionMode string `json:"permission_mode"`
			AgentMode      string `json:"agent_mode"`
			Previous       string `json:"previous"`
			Cause          string `json:"cause"`
		}
		_ = json.Unmarshal(e.Data, &m)
		mode := firstNonEmpty(m.PermissionMode, m.AgentMode)
		if m.AgentMode != "" {
			c.agentMode = m.AgentMode
		}
		if mode == "" || m.Cause == "start" {
			break
		}
		// The agent's own word for the change (current_mode_update) came
		// just before: one line, in Paddock's.
		if it := c.last("notice"); it != nil && it.Note != nil && it.Note.Kind == "mode" && it.ID == c.modeAt {
			it.Note.Title, it.Text = mode, "Mode: "+mode
			break
		}
		if mode != m.Previous {
			c.note(e.Time, "Mode: "+mode, Note{Kind: "mode", Title: mode})
			c.modeAt = c.items[len(c.items)-1].ID
		}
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
			// Compact: Paddock's own compaction between turns: start,
			// end or failed.
			Compact string `json:"compact"`
			Percent int    `json:"percent"`
			// Model: the agent could not be put on the session's model
			// (agentd.ModelRefusal).
			Model *struct {
				Agent  string `json:"agent"`
				Asked  string `json:"asked"`
				Actual string `json:"actual"`
			} `json:"model"`
			// Advisor: the team's advisor objected, held a done report, saw it
			// go through over its objection, or answered the person
			// (internal/team advisor.go).
			Advisor *struct {
				Kind     string `json:"kind"`
				Model    string `json:"model"`
				Question string `json:"question"`
				Answer   string `json:"answer"`
			} `json:"advisor"`
		}
		_ = json.Unmarshal(e.Data, &m)
		if e.Kind == "notice" && c.agentReview(e.Time, e.Data) { // review.go
			break
		}
		if a := m.Advisor; e.Kind == "notice" && a != nil && a.Kind != "" {
			sev := "warning"
			if a.Kind == "answer" {
				sev = "info"
			}
			c.note(e.Time, m.Message, Note{Kind: "advisor_" + a.Kind, Severity: sev, Title: a.Question, Detail: a.Answer, Agent: a.Model})
			break
		}
		if e.Kind == "notice" && m.Compact != "" {
			c.autoCompact(e.Time, m.Compact, m.Percent, m.Message)
			break
		}
		if r := m.Model; e.Kind == "notice" && r != nil && r.Asked != "" {
			c.note(e.Time, m.Message, Note{Kind: "model_refused", Severity: "warning", Agent: r.Agent, Title: r.Asked, Detail: r.Actual})
			break
		}
		c.add(Item{Kind: e.Kind, Time: e.Time, Text: m.Message})
	}
}

func (c *conversation) update(t time.Time, raw json.RawMessage, attachmentURL func(hash string) string) {
	var head struct {
		Kind    string `json:"sessionUpdate"`
		Content struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			MimeType string `json:"mimeType"`
		} `json:"content"`
		Entries  []PlanEntry `json:"entries"`
		Commands []Command   `json:"availableCommands"`
		Title    string      `json:"title"`
		Session  string      `json:"sessionId"`
		// subagent_update: of the sub-agent a tool call runs.
		ToolCall string `json:"toolCallId"`
		Message  string `json:"message"`
		// MessageID is ACP's own name for the message a chunk belongs to
		// (codex-acp sends it).
		MessageID string `json:"messageId"`
		Thought   string `json:"thought"`
		Status    string `json:"status"`
		Meta      struct {
			Paddock struct {
				Message string `json:"message"`
			} `json:"paddock"`
		} `json:"_meta"`
		Options []wireOption `json:"configOptions"` // config_option_update
	}
	_ = json.Unmarshal(raw, &head)
	switch head.Kind {
	case "compaction_update", "compaction_summary_chunk":
		c.compaction(t, head.Kind, raw, head.Content.Text)
	case "notice":
		var n struct {
			Severity    string `json:"severity"`
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		_ = json.Unmarshal(raw, &n)
		if n.Title == "" {
			n.Title, n.Description = n.Description, ""
		}
		if n.Title == "" {
			break
		}
		text := n.Title
		if n.Description != "" {
			text += " · " + n.Description
		}
		// A notice told again (the next retry) takes the place of the last.
		if it := c.last("notice"); it != nil && it.Note != nil && it.Note.Kind == "notice" && it.Note.Title == n.Title {
			it.Time, it.Text, it.Note.Severity, it.Note.Detail = t, text, n.Severity, n.Description
			break
		}
		c.note(t, text, Note{Kind: "notice", Severity: n.Severity, Title: n.Title, Detail: n.Description})
	case "current_mode_update":
		var m struct {
			ModeID string `json:"currentModeId"`
		}
		_ = json.Unmarshal(raw, &m)
		if m.ModeID == "" || m.ModeID == c.agentMode {
			break
		}
		known := c.agentMode != ""
		c.agentMode = m.ModeID
		if known {
			c.note(t, "Mode: "+m.ModeID, Note{Kind: "mode", Title: m.ModeID})
			c.modeAt = c.items[len(c.items)-1].ID
		}
	case "config_option_update":
		c.options = configOptions(head.Options)
		var o struct {
			Options []struct {
				ID           string          `json:"id"`
				Category     string          `json:"category"`
				CurrentValue json.RawMessage `json:"currentValue"`
				Options      []struct {
					Value   string        `json:"value"`
					Name    string        `json:"name"`
					Options []ModelOption `json:"options"`
				} `json:"options"`
			} `json:"configOptions"`
		}
		_ = json.Unmarshal(raw, &o)
		for _, opt := range o.Options {
			if opt.Category != "model" && (opt.Category != "" || opt.ID != "model") {
				continue
			}
			// The models offered now, groups flattened.
			var models []ModelOption
			for _, v := range opt.Options {
				if len(v.Options) > 0 {
					models = append(models, v.Options...)
				} else {
					models = append(models, ModelOption{Value: v.Value, Name: v.Name})
				}
			}
			c.models = models
			var cur string
			_ = json.Unmarshal(opt.CurrentValue, &cur)
			if cur == "" || cur == c.model {
				break
			}
			known := c.model != ""
			c.model = cur
			if known {
				name := cur
				for _, m := range models {
					if m.Value == cur && m.Name != "" {
						name = m.Name
					}
				}
				c.note(t, "Model: "+name, Note{Kind: "model", Title: name})
			}
			break
		}
	case "session_info_update":
		if head.Title != "" && head.Title != c.title {
			known := c.title != ""
			c.title = head.Title
			if known {
				c.note(t, "Title: "+head.Title, Note{Kind: "title", Title: head.Title})
			}
		}
	case "agent_message_chunk":
		if head.Content.Type == "image" {
			// An image the agent shows goes with its message.
			im, ok := imageOf(head.Content.Data, head.Content.MimeType, attachmentURL)
			if !ok {
				break
			}
			if it := c.last("agent"); it != nil {
				it.Images = append(it.Images, im)
			} else {
				c.add(Item{Kind: "agent", Time: t, Images: []Attachment{im}})
			}
			break
		}
		mid := head.Meta.Paddock.Message
		if mid == "" {
			mid = head.MessageID
		}
		if mid != "" {
			// The driver names the message a chunk belongs to: it goes on
			// in its own item even when something came in between (a
			// message the user sent while the agent wrote), and the next
			// message is an item of its own, not more of this one.
			if it := c.byID(c.msgItem); it != nil && mid == c.msg {
				it.Text = capText(it.Text + head.Content.Text)
				break
			}
			c.add(Item{Kind: "agent", Time: t, Text: head.Content.Text})
			c.msg, c.msgItem = mid, c.items[len(c.items)-1].ID
			break
		}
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
		if c.subagentTool(t, tc, attachmentURL) {
			c.noteFiles(tc)
			break
		}
		tool := toolOf(tc)
		for i := range tool.Images {
			if attachmentURL != nil {
				tool.Images[i].URL = attachmentURL(tool.Images[i].Hash)
			}
		}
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
		c.delegated(tc.ToolCallID)
		c.noteFiles(tc)
	case "async_task_spawned", "async_task_progress", "async_task_state_update":
		c.task(t, head.Kind, raw)
	case "review_update":
		c.reviewUpdate(t, raw)
	case "plan":
		c.plan = head.Entries
	case "available_commands_update":
		c.commands = head.Commands
	case "subagent_update":
		if head.ToolCall != "" {
			c.subagentNews(t, head.ToolCall, head.Message, head.Thought, head.Status)
			break
		}
		c.add(Item{Kind: "subagent", Time: t, Sub: &SubAgentRef{SessionID: head.Session, Name: head.Title, Status: StatusRunning}})
	}
}

// note adds a quiet line (model.go Note).
func (c *conversation) note(t time.Time, text string, n Note) {
	c.add(Item{Kind: "notice", Time: t, Text: text, Note: &n})
}

// autoCompact folds Paddock's own compaction (agentd runs the agent's
// compact command between turns) into the line the agent's compaction
// makes: "Compacting at 82% of the context" while it runs, then "Context
// compacted" with what the agent told; "Could not free context" is a
// warning of its own.
func (c *conversation) autoCompact(t time.Time, phase string, percent int, message string) {
	switch phase {
	case "start":
		c.note(t, message, Note{Kind: "compaction", Running: true, Percent: percent})
	case "end":
		it := c.last("notice")
		if it == nil || it.Note == nil || it.Note.Kind != "compaction" {
			c.note(t, "Context compacted", Note{Kind: "compaction"})
			break
		}
		it.Note.Running = false
		it.Text = "Context compacted"
	case "failed":
		c.note(t, message, Note{Kind: "notice", Severity: "warning", Title: message})
	}
}

// compaction folds the agent's compacting of its context into one line:
// "Compacting…" while it runs, then that it was compacted, with the
// tokens before and after when the agent tells them, and its summary.
func (c *conversation) compaction(t time.Time, kind string, raw json.RawMessage, chunk string) {
	var u struct {
		Status       string `json:"status"`
		TokensBefore int64  `json:"tokensBefore"`
		TokensAfter  int64  `json:"tokensAfter"`
		PreTokens    int64  `json:"preTokens"`
		PostTokens   int64  `json:"postTokens"`
		Summary      string `json:"summary"`
	}
	_ = json.Unmarshal(raw, &u)
	starts := false
	switch u.Status {
	case "started", "in_progress", "pending", "compacting":
		starts = kind == "compaction_update"
	}
	it := c.last("notice")
	if it == nil || it.Note == nil || it.Note.Kind != "compaction" || (starts && !it.Note.Running) {
		c.note(t, "", Note{Kind: "compaction", Running: starts})
		it = &c.items[len(c.items)-1]
	}
	n := it.Note
	if kind == "compaction_summary_chunk" {
		n.Detail = capText(n.Detail + chunk)
	} else {
		if v := max(u.TokensBefore, u.PreTokens); v > 0 {
			n.Before = v
		}
		if v := max(u.TokensAfter, u.PostTokens); v > 0 {
			n.After = v
		}
		if u.Summary != "" {
			n.Detail = capText(u.Summary)
		}
		n.Running = starts
	}
	it.Text = "Context compacted"
	if n.Running {
		it.Text = "Compacting context…"
		if n.Percent > 0 {
			it.Text = fmt.Sprintf("Compacting at %d%% of the context", n.Percent)
		}
	}
}

// imageOf is an image the agent sent (base64) as an attachment: named by
// the hash of its bytes, under which agentd keeps it (Session.keepImage),
// so the conversation holds no image data.
func imageOf(data, mime string, attachmentURL func(hash string) string) (Attachment, bool) {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(raw) == 0 {
		return Attachment{}, false
	}
	sum := sha256.Sum256(raw)
	a := Attachment{Hash: hex.EncodeToString(sum[:]), Mime: mime}
	if attachmentURL != nil {
		a.URL = attachmentURL(a.Hash)
	}
	return a, true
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
				Type     string `json:"type"`
				Text     string `json:"text"`
				Data     string `json:"data"`
				MimeType string `json:"mimeType"`
			} `json:"content"`
		}
		_ = json.Unmarshal(raw, &c)
		switch c.Type {
		case "diff":
			t.Diff += UnifiedDiff(c.Path, c.OldText, c.NewText)
		case "terminal":
			t.term = c.Terminal
		case "content":
			if c.Content.Type == "image" {
				if im, ok := imageOf(c.Content.Data, c.Content.MimeType, nil); ok {
					t.Images = append(t.Images, im)
				}
			}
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
	if len(src.Images) > 0 {
		dst.Images = src.Images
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
// session: the call itself becomes a sub-agent item, and the calls it makes
// become its steps instead of items of the conversation. A call is a
// sub-agent's by the rule the team's tree uses too (internal/subagent:
// Claude Code's Task and Agent tools, and the spawn tools other agents
// have); a call is a sub-agent's step when its _meta names the call it
// belongs to (claudeCode.parentToolUseId, or paddock.parentToolCallId).
// Paddock's delegate tool starts a session of its own: its call stays a
// tool row until it tells which, then it becomes a card that opens it. It
// reports whether tc was taken.
func (c *conversation) subagentTool(t time.Time, tc AgentdToolCall, attachmentURL func(string) string) bool {
	cc := tc.Meta.ClaudeCode
	id := tc.ToolCallID
	if parent := firstNonEmpty(cc.Parent, tc.Meta.Paddock.Parent, c.steps[id]); parent != "" {
		i, ok := c.tools[parent]
		if !ok || c.items[i].Sub == nil {
			return c.subs[parent] != (time.Time{}) // its card left the window
		}
		sub := c.items[i].Sub
		step := c.stepOf(tc, attachmentURL)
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
		if step.Title != "" {
			sub.Live, sub.LiveKind = step.Title, "tool"
		}
		return true
	}
	title := tc.Title
	if i, ok := c.tools[id]; ok && title == "" && c.items[i].Tool != nil {
		title = c.items[i].Tool.Title // an update leaves it out
	}
	call, isSub := subagent.Of(title, tc.RawInput, cc.ToolName)
	if _, known := c.subs[id]; !known && !isSub {
		return false
	}
	sub := c.subItem(t, id)
	if sub == nil {
		return true // its card left the window
	}
	if sub.SessionID != "" {
		// A delegate's card: its session has the steps.
		c.subEnd(t, id, sub, tc)
		return true
	}
	if isSub {
		if call.Type != "" && !genericSubagent[strings.ToLower(call.Type)] {
			sub.Name = call.Type
		}
		task := call.Description
		if call.Placeholder {
			task = ""
			if tc.Title != "" && tc.Title != "Task" {
				task = tc.Title
			}
		}
		if task != "" {
			sub.Task = task
		}
	}
	c.subEnd(t, id, sub, tc)
	return true
}

// genericSubagent are types that say nothing: the card is just a sub-agent.
var genericSubagent = map[string]bool{"subagent": true, "sub-agent": true, "general-purpose": true, "agent": true, "task": true}

// stepOf is a sub-agent's tool call as a step.
func (c *conversation) stepOf(tc AgentdToolCall, attachmentURL func(string) string) *ToolCall {
	step := toolOf(tc)
	for i := range step.Images {
		if attachmentURL != nil {
			step.Images[i].URL = attachmentURL(step.Images[i].Hash)
		}
	}
	return step
}

// subItem is the card of the sub-agent that tool call id runs, made when it
// has none: a tool row the call began as (before its input said what it
// is) becomes it. It is nil when the card has left the window.
func (c *conversation) subItem(t time.Time, id string) *SubAgentRef {
	i, ok := c.tools[id]
	if ok {
		it := &c.items[i]
		if it.Sub == nil {
			it.Kind, it.Sub = "subagent", &SubAgentRef{Name: "Sub-agent", Status: StatusRunning, ToolCall: id}
			if it.Tool != nil {
				it.Sub.Task = it.Tool.Title
				it.Tool = nil
			}
			c.subs[id] = it.Time
			if it.Time.IsZero() {
				c.subs[id] = t
			}
		}
		return it.Sub
	}
	if _, seen := c.subs[id]; seen {
		return nil
	}
	c.subs[id] = t
	c.tools[id] = len(c.items)
	c.add(Item{Kind: "subagent", Time: t, Sub: &SubAgentRef{Name: "Sub-agent", Status: StatusRunning, ToolCall: id}})
	if i, ok = c.tools[id]; !ok {
		return nil
	}
	return c.items[i].Sub
}

// subEnd takes a sub-agent call's status and result.
func (c *conversation) subEnd(t time.Time, id string, sub *SubAgentRef, tc AgentdToolCall) {
	switch tc.Status {
	case "completed", "failed":
		sub.Status = StatusDone
		if tc.Status == "failed" {
			sub.Status = StatusError
		}
		sub.Duration = t.Sub(c.subs[id]).Seconds()
		if out := strings.TrimSpace(toolOf(tc).Output); out != "" {
			sub.Summary = capRunes(out, 280)
			if sub.SessionID == "" {
				sub.Final = capText(out)
			}
		}
	}
}

// subagentNews folds a subagent_update of the sub-agent a tool call runs: its
// latest message or thought, or its status.
func (c *conversation) subagentNews(t time.Time, id, message, thought, status string) {
	sub := c.subItem(t, id)
	if sub == nil {
		return
	}
	if message != "" {
		sub.Message, sub.Live, sub.LiveKind = capText(message), capRunes(message, 400), "message"
	}
	if thought != "" {
		sub.Live, sub.LiveKind = capRunes(thought, 400), "thought"
	}
	switch status {
	case "completed", "done":
		sub.Status = StatusDone
	case "failed", "error", "errored":
		sub.Status = StatusError
	case "running", "in_progress":
		sub.Status = StatusRunning
	}
}

// delegated turns the call of Paddock's delegate tool into a card that opens
// the session it started, once its answer says which.
func (c *conversation) delegated(id string) {
	i, ok := c.tools[id]
	if !ok || c.items[i].Tool == nil || !subagent.Delegate(c.items[i].Tool.Title) {
		return
	}
	it := &c.items[i]
	session, name := subagent.Delegated(it.Tool.Output)
	if session == "" {
		return
	}
	var in struct {
		Task string `json:"task"`
	}
	_ = json.Unmarshal([]byte(it.Tool.Input), &in)
	it.Kind, it.Sub = "subagent", &SubAgentRef{SessionID: session, Name: firstNonEmpty(name, "Sub-agent"), Task: firstLine(in.Task, 200), Status: StatusRunning}
	it.Tool = nil
	c.subs[id] = it.Time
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
