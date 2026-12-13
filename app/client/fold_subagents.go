package client

import (
	"encoding/json"
	"strings"
	"time"

	"paddock/internal/subagent"
)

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
	parent := nonEmpty(cc.Parent, tc.Meta.Paddock.Parent, c.steps[id])
	if parent == "" {
		parent = c.workflowStep(t, tc) // workflow.go
	}
	if parent != "" {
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
	if tc.Status == "completed" && (sub.Background || subagent.Launched(toolOf(tc).Output)) {
		// sent to the background: the call only says it started; its
		// task ends it (taskSub)
		sub.Background = true
		return
	}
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
	it.Kind, it.Sub = "subagent", &SubAgentRef{SessionID: session, Name: nonEmpty(name, "Sub-agent"), Task: firstLine(in.Task, 200), Status: StatusRunning}
	it.Tool = nil
	c.subs[id] = it.Time
}

// maxSteps is how many steps a sub-agent item keeps.
const maxSteps = 200

// IsDelegate tells whether a call's title is Paddock's delegate tool,
// which hands a task to a teammate (or starts one).
func IsDelegate(title string) bool { return subagent.Delegate(title) }

// taskSub folds a background task into the card of the sub-agent whose
// call started it (Claude Code's Agent tool with run_in_background): it
// runs until the task ends, which ends it with the task's summary. It
// reports whether the task is such a sub-agent's.
func (c *conversation) taskSub(t time.Time, toolCall, state, summary string) bool {
	if toolCall == "" {
		return false
	}
	i, ok := c.tools[toolCall]
	if !ok || c.items[i].Sub == nil || c.items[i].Sub.SessionID != "" {
		return false
	}
	sub := c.items[i].Sub
	sub.Background = true
	if summary != "" {
		sub.Summary, sub.Final = capRunes(summary, 280), capText(summary)
	}
	switch state {
	case "completed":
		sub.Status = StatusDone
	case "failed":
		sub.Status = StatusError
	case "stopped":
		sub.Status = StatusStopped
	default:
		sub.Status = StatusRunning
		return true
	}
	if start, ok := c.subs[toolCall]; ok && !start.IsZero() {
		sub.Duration = t.Sub(start).Seconds()
	}
	return true
}

// settleSubagents stops unfinished sub-agent cards when the parent turn
// ends, except for tool calls with an active background task.
func (c *conversation) settleSubagents(t time.Time) {
	live := make(map[string]bool)
	for _, task := range c.tasks {
		if task.Running() {
			if task.ToolCall == "" {
				return
			}
			live[task.ToolCall] = true
		}
	}
	for id, start := range c.subs {
		i, ok := c.tools[id]
		if !ok || live[id] {
			continue
		}
		if sub := c.items[i].Sub; sub != nil && sub.Status == StatusRunning {
			sub.Status = StatusStopped
			sub.Duration = t.Sub(start).Seconds()
		}
	}
}
