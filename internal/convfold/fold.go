// Package convfold folds a session's agentd events into the conversation
// a page shows: its items (messages, thoughts, tool calls, sub-agents,
// approvals, notices…), and the plan, changed files, commands, models,
// modes, queue, background tasks, goal and holds beside them. It is the
// one fold (docs/DESIGN-代码结构.md 六): the Hub runs it and streams what
// it folded (agentd's /v1/sessions/{id}/items), and the app runs it itself
// only for a Hub from before 0.0.22, which streams raw events.
package convfold

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Conv folds a session's agentd events into the items, plan,
// files and commands the session page shows.
type Conv struct {
	tr      func(string) string // the fold's own words, in the page's language
	lastSeq int64
	items   []Item
	tools   map[string]int // toolCallId → index in items
	// subs: a sub-agent's tool call id → when it started; steps: a step's
	// tool call id → its sub-agent's (see subagentTool).
	subs  map[string]time.Time
	steps map[string]string
	// runs: a Claude Code Workflow run's id → the call that started it
	// (workflow.go).
	runs  map[string]string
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
	ended   bool      // a turn ended and no prompt has come since
	endedAt time.Time // when it did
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
	cuts      int // the rewinds folded in: a mirror cannot drop its last items, it starts over
	unbounded bool
}

// New is an empty conversation whose own words are in tr's language (nil:
// English; Translator, or the app's own table).
func New(tr func(string) string) *Conv {
	return &Conv{tr: tr, tools: map[string]int{}, perms: map[string]int{}, files: map[string]*ChangedFile{},
		subs: map[string]time.Time{}, steps: map[string]string{}, runs: map[string]string{}, terms: map[string]*termOutput{}}
}

// termOutput is an ACP terminal's output so far and the tool call showing it.
type termOutput struct {
	tool string
	out  string
}

// last returns the last item if it has kind k.
func (c *Conv) last(k string) *Item {
	if n := len(c.items); n > 0 && c.items[n-1].Kind == k {
		return &c.items[n-1]
	}
	return nil
}

// byID finds one of the latest items by its id (a message still being
// written is never far from the end).
func (c *Conv) byID(id string) *Item {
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

func (c *Conv) add(it Item) {
	c.nextID++
	it.at = c.lastSeq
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
func (c *Conv) trim() {
	items, n := TrimWindow(c.items)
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

// rewound takes away what came from the event from on: the messages the
// person took back, with the work they led to. Those trimmed before the
// window are gone from it already.
func (c *Conv) rewound(from int64) {
	n := slices.IndexFunc(c.items, func(it Item) bool { return it.at >= from })
	if from <= 0 || n < 0 {
		return
	}
	if n > 0 && c.items[n-1].Kind == "checkpoint" && c.items[n-1].at == from-1 {
		n-- // taken as the message came: its line says nothing alone
	}
	c.items = append([]Item(nil), c.items[:n]...)
	for _, m := range []map[string]int{c.tools, c.perms} {
		maps.DeleteFunc(m, func(_ string, i int) bool { return i >= n })
	}
	c.msg, c.msgItem, c.modeAt = "", "", ""
	c.cuts++
}

// window returns a copy of the items in memory, led by a notice for those
// dropped.
func (c *Conv) window() []Item {
	out := make([]Item, 0, len(c.items)+1)
	if c.dropped > 0 && len(c.items) > 0 {
		out = append(out, OlderNotice(c.dropped, c.items[0]))
	}
	for _, it := range c.items {
		if it.Kind != HiddenItem {
			out = append(out, it)
		}
	}
	return out
}

// HiddenItem is the kind of an item kept for its place (the indexes into
// the items) but never shown: a permission Paddock granted for one of its
// own tools, whose call shows as itself.
const HiddenItem = "hidden"

// apply folds one event in.
func (c *Conv) apply(e AgentdEvent, attachmentURL func(hash string) string) {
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
		// A prompt that follows a turn's end starts a turn of its own, however
		// it was handed over (a team message steered into a turn just over).
		if c.ended {
			p.Steered = false
		}
		c.ended, c.endedAt = false, time.Time{}
		it := Item{Kind: "user", Seq: e.Seq, Time: e.Time, Text: p.Text, Steered: p.Steered, Goal: p.Origin == "goal", Resumed: p.Origin == "allowance"}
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
		if p.Origin != "" && !it.Goal && !it.Resumed {
			it.Kind = "notice"
			it.Note = &Note{Kind: "prompt_" + p.Origin, Title: PromptSource(p.Origin), Detail: p.Text}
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
			ID        string `json:"id"`
			Title     string `json:"title"`
			Kind      string `json:"kind"`
			URL       string `json:"url"`
			Presented *bool  `json:"presented"`
			Versions  []struct {
				Source string `json:"source"`
			} `json:"versions"`
		}
		_ = json.Unmarshal(e.Data, &d)
		if d.ID == "" || d.Kind == "diff" && strings.HasPrefix(d.URL, "diff://") || !foldPresented(d.Presented, d.Versions) {
			break
		}
		if n := len(c.items); n > 0 && c.items[n-1].Kind == "deliverable" && c.items[n-1].Deliverable == d.ID {
			break
		}
		c.add(Item{Kind: "deliverable", Time: e.Time, Deliverable: d.ID, Text: d.Title})
	case "permission":
		var a struct {
			ID       string         `json:"id"`
			ToolCall AgentdToolCall `json:"tool_call"`
		}
		_ = json.Unmarshal(e.Data, &a)
		c.perms[a.ID] = len(c.items)
		c.add(Item{Kind: "permission", Time: e.Time, Text: a.ToolCall.Title, Approval: a.ID, Tool: ToolOf(a.ToolCall)})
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
			if !c.busy && it.Tool != nil && r.Outcome == "selected" && !strings.HasPrefix(r.Kind, "reject") {
				// Let run between turns: a background agent's call, whose
				// end nothing tells (workflow.go).
				c.endOpen(it.Tool.ID, "background")
			}
			if r.Auto && r.By == "paddock" && r.Outcome == "selected" { // Paddock's own tool: its call says enough
				it.Kind = HiddenItem
				break
			}
			verdict := c.zh(strings.ReplaceAll(r.Kind, "_", " "))
			it.Answer = r.Kind
			if r.Outcome == "cancelled" {
				verdict = c.zh("cancelled")
				it.Answer = "cancelled"
			}
			if r.By == "secretary" { // the secretary answered it for the person (secretary.go)
				verdict += c.zh(" (by Secretary Bot)")
				it.Quiet = r.Outcome != "cancelled"
			} else if r.Auto {
				verdict += c.zh(" (auto)")
				it.Quiet = r.Outcome != "cancelled"
			}
			it.Text = strings.TrimSpace(it.Text + " · " + verdict)
		}
	case "turn_end":
		c.busy = false
		c.ended, c.endedAt = true, e.Time
		c.endTurnTools() // workflow.go
		var t struct {
			StopReason string `json:"stop_reason"`
			Error      string `json:"error"`
			ErrorKind  string `json:"error_kind"`
		}
		_ = json.Unmarshal(e.Data, &t)
		switch {
		case t.ErrorKind == "account_mismatch": // the account event told it, with the ways out
		case t.ErrorKind == "allowance": // the allowance event told it, with when it goes on
		case t.ErrorKind == "claude_question": // a notice told it, and the question's card asks it
		case t.Error != "":
			c.add(Item{Kind: "error", Time: e.Time, Text: t.Error})
		case t.StopReason == "cancelled":
			// Stopped: a quiet line says so (the working line just went).
			c.signIn = nil
			c.add(Item{Kind: "notice", Time: e.Time, Text: c.zh("Stopped"), Note: &Note{Kind: "stopped", Severity: "info", Title: "Stopped"}})
		default:
			c.signIn = nil // a turn went through
		}
	case "checkpoint":
		var cp struct {
			N       int    `json:"n"`
			Commit  string `json:"commit"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(e.Data, &cp)
		if cp.Commit != "" {
			c.add(Item{Kind: "checkpoint", Time: e.Time, Text: fmt.Sprintf(c.zh("Checkpoint %d"), cp.N), Detail: CheckpointText(cp.Message, c.tr)})
		} else {
			var r struct {
				Restored int `json:"restored"`
			}
			_ = json.Unmarshal(e.Data, &r)
			c.add(Item{Kind: "checkpoint", Time: e.Time, Text: fmt.Sprintf(c.zh("Restored checkpoint %d"), r.Restored)})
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
			c.queue, c.paused = nil, false // what waited is gone with the agent; what a failed start keeps is told after
			c.endTurnTools()
			c.signIn, c.allow = nil, nil
			c.tasksGone(e.Time)
		}
		if s.Status == "idle" || s.Status == "stopped" || s.Status == "exited" || s.Status == "error" {
			c.settleSubagents(e.Time)
		}
	case "queue":
		var q struct {
			Queue  []QueuedPrompt `json:"queue"`
			Paused bool           `json:"paused"`
		}
		_ = json.Unmarshal(e.Data, &q)
		c.queue = slices.DeleteFunc(q.Queue, func(p QueuedPrompt) bool {
			return p.Origin != "" || strings.HasPrefix(p.Text, "[Paddock review]")
		})
		c.paused = q.Paused && len(c.queue) > 0
		if !q.Paused && c.signIn != nil {
			c.signIn = nil // let go on (Retry)
		}
	case "allowance":
		c.allowance(e.Time, e.Data)
	case "outage":
		c.outage(e.Time, e.Data)
	case "goal":
		c.goalEvent(e.Data)
	case "account_switch":
		var a struct {
			From   string    `json:"from"`
			To     string    `json:"to"`
			Route  string    `json:"route"`
			Model  string    `json:"model"`
			Why    string    `json:"why"`
			Window string    `json:"window"`
			Until  time.Time `json:"until"`
		}
		_ = json.Unmarshal(e.Data, &a)
		text := "Moved to " + nonEmpty(a.To, a.Route)
		if a.From != "" {
			text = "Moved from " + a.From + " to " + nonEmpty(a.To, a.Route)
		}
		c.note(e.Time, text, Note{Kind: "account_switch", Severity: "info", Title: a.To, Detail: a.From, Why: a.Why, Window: a.Window,
			Until: a.Until, Route: a.Route, Model: a.Model})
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
			Options []WireOption `json:"configOptions"`
		}
		_ = json.Unmarshal(e.Data, &r)
		c.models, c.steer = r.Models, r.Steer
		c.options = ConfigOptions(r.Options)
		c.queue, c.paused = nil, false // a restarted agent starts with none
		c.tasksGone(e.Time)
		c.model, c.agentMode, c.modes = r.Model, r.Mode, nil
		if r.Modes != nil {
			c.modes, c.agentMode = r.Modes.Available, nonEmpty(r.Modes.Current, r.Mode)
		}
	case "config":
		var r struct {
			Options []WireOption `json:"configOptions"`
		}
		if json.Unmarshal(e.Data, &r) == nil && r.Options != nil {
			c.options = ConfigOptions(r.Options)
		}
	case "mode":
		var m struct {
			PermissionMode string `json:"permission_mode"`
			AgentMode      string `json:"agent_mode"`
			Previous       string `json:"previous"`
			Cause          string `json:"cause"`
		}
		_ = json.Unmarshal(e.Data, &m)
		mode := nonEmpty(m.PermissionMode, m.AgentMode)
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
		tm.out = CapText(tm.out)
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
			// Note names a quiet line of Paddock's own (internal/team:
			// "team_tools", "browser"; agentd claudeask.go: "compat",
			// "claude_question"): the message is its words, Detail more.
			Note   string `json:"note"`
			Detail string `json:"detail"`
			// MCP: the program started again on MCP servers that changed
			// (agentd mcpreload.go).
			MCP *mcpChange `json:"mcp"`
			// Rewind: the person went back to before the event Seq
			// (internal/team Rewind); Restored, the files too.
			Rewind *struct {
				Seq      int64 `json:"seq"`
				Restored int   `json:"restored"`
			} `json:"rewind"`
		}
		_ = json.Unmarshal(e.Data, &m)
		if r := m.Rewind; e.Kind == "notice" && r != nil {
			c.rewound(r.Seq)
			text := "Rewound"
			if r.Restored > 0 {
				text = "Rewound, files too"
			}
			c.add(Item{Kind: "checkpoint", Time: e.Time, Text: c.zh(text), Detail: m.Message})
			break
		}
		if e.Kind == "notice" && m.MCP != nil {
			text := c.mcpText(*m.MCP)
			c.note(e.Time, text, Note{Kind: "mcp", Severity: "info", Title: text})
			break
		}
		if e.Kind == "notice" && m.Note != "" {
			text := c.zh(m.Message)
			if why, ok := strings.CutPrefix(m.Detail, "reason: "); ok {
				text += " · " + c.zh("reason: ") + c.zh(why)
			} else if m.Detail != "" {
				text += " · " + m.Detail
			}
			sev := "info"
			if m.Note == "slow_start" { // agentd kept.go: something to do
				sev = "warning"
			}
			c.note(e.Time, text, Note{Kind: m.Note, Severity: sev, Title: m.Message, Detail: m.Detail})
			break
		}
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

func (c *Conv) update(t time.Time, raw json.RawMessage, attachmentURL func(hash string) string) {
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
		Options []WireOption `json:"configOptions"` // config_option_update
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
		c.options = ConfigOptions(head.Options)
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
				it.Text = CapText(it.Text + head.Content.Text)
				break
			}
			c.add(Item{Kind: "agent", Time: t, Text: head.Content.Text})
			c.msg, c.msgItem = mid, c.items[len(c.items)-1].ID
			break
		}
		if it := c.last("agent"); it != nil {
			it.Text = CapText(it.Text + head.Content.Text)
		} else {
			c.add(Item{Kind: "agent", Time: t, Text: head.Content.Text})
		}
	case "agent_thought_chunk":
		if it := c.last("thought"); it != nil {
			it.Text = CapText(it.Text + head.Content.Text)
			it.Duration = t.Sub(c.thoughtStart).Seconds()
		} else {
			c.thoughtStart = t
			c.add(Item{Kind: "thought", Time: t, Text: head.Content.Text})
		}
	case "user_message_chunk":
		if it := c.last("user"); it != nil {
			it.Text = CapText(it.Text + head.Content.Text)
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
		tool := ToolOf(tc)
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
		c.workflowRun(tc) // workflow.go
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
func (c *Conv) note(t time.Time, text string, n Note) {
	c.add(Item{Kind: "notice", Time: t, Text: text, Note: &n})
}

// autoCompact folds Paddock's own compaction (agentd runs the agent's
// compact command between turns) into the line the agent's compaction
// makes: "Compacting at 82% of the context" while it runs, then "Context
// compacted" with what the agent told; "Could not free context" is a
// warning of its own.
func (c *Conv) autoCompact(t time.Time, phase string, percent int, message string) {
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
func (c *Conv) compaction(t time.Time, kind string, raw json.RawMessage, chunk string) {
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
		n.Detail = CapText(n.Detail + chunk)
	} else {
		if v := max(u.TokensBefore, u.PreTokens); v > 0 {
			n.Before = v
		}
		if v := max(u.TokensAfter, u.PostTokens); v > 0 {
			n.After = v
		}
		if u.Summary != "" {
			n.Detail = CapText(u.Summary)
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

// CheckpointText is agentd's checkpoint message in the language of tr
// (nil: English): "before turn N: <prompt>" is the one it writes itself.
func CheckpointText(m string, tr func(string) string) string {
	zh := func(s string) string {
		if tr == nil {
			return s
		}
		return tr(s)
	}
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

func capRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// foldPresented reports whether a deliverable announced in a session's
// log is one an agent presented: files a tool wrote stay on the
// Deliverables page (older Hubs announced them too, and older events
// carry no presented flag, only their versions' sources).
func foldPresented(presented *bool, versions []struct {
	Source string `json:"source"`
}) bool {
	if presented != nil {
		return *presented
	}
	for _, v := range versions {
		if v.Source != "" && v.Source != "auto" {
			return true
		}
	}
	return false
}

// PromptSource names where a prompt the person did not type came from, in
// English for nui.T: the source of its folded card in the conversation.
func PromptSource(origin string) string {
	switch origin {
	case "advisor":
		return "Advisor"
	case "review":
		return "Review"
	case "team":
		return "Teammate"
	case "task":
		return "Background task"
	case "approval":
		return "Approval"
	case "allowance":
		return "Quota"
	case "goal":
		return "Goal"
	case "secretary":
		return "Secretary Bot"
	default:
		return "Paddock"
	}
}
