package convfold

import (
	"encoding/json"
	"strings"
	"time"

	"paddock/internal/subagent"
)

// Claude Code's Workflow tool starts a run of agents in the background and
// answers at once with the run's id. Its adapter shows an agent's tool call
// only when the call's permission is asked, with no parent and no end: in
// the owner's conversation hundreds of such calls stayed rows of their own,
// each "waiting", never folding. Here a call whose input names a run's
// worktree (subagent.InRun) is a step of the run's card, the Workflow call
// turned into one; and a call nothing will end is shown ended (ToolCall.Ended):
// the Hub ends it (internal/agentd opencalls.go), and so does the
// conversation itself for a log from before that: at the end of its turn,
// or when it is let run between turns.

// workflowRun notes the run a Workflow call started, from its answer.
func (c *Conv) workflowRun(tc AgentdToolCall) {
	if tc.Status != "completed" || tc.Meta.ClaudeCode.ToolName != "Workflow" {
		return
	}
	i, ok := c.tools[tc.ToolCallID]
	if !ok || c.items[i].Tool == nil {
		return
	}
	if run := subagent.WorkflowRun(c.items[i].Tool.Output); run != "" {
		c.runs[run] = tc.ToolCallID
	}
}

// workflowStep is the Workflow call that tool call tc is a step of, its row
// made the run's card; "" when it is none's (or already shown).
func (c *Conv) workflowStep(t time.Time, tc AgentdToolCall) string {
	if len(c.runs) == 0 || len(tc.RawInput) == 0 {
		return ""
	}
	if _, shown := c.tools[tc.ToolCallID]; shown {
		return ""
	}
	in := string(tc.RawInput)
	for run, call := range c.runs {
		if !subagent.InRun(in, run) {
			continue
		}
		i, ok := c.tools[call]
		if !ok {
			return call // the card left the window: so does the step
		}
		if it := &c.items[i]; it.Sub == nil && it.Tool != nil {
			out := it.Tool.Output
			it.Kind, it.Sub = "subagent", &SubAgentRef{Name: "Workflow", Task: workflowSummary(out, it.Tool.Title),
				Status: StatusDone, Duration: it.Duration, ToolCall: call, Background: true, Workflow: true}
			it.Tool = nil
			c.subs[call] = nonZero(it.Time, t)
		}
		return call
	}
	return ""
}

// workflowSummary is the line a Workflow call's answer sums its run up in.
func workflowSummary(out, title string) string {
	var s string
	if json.Unmarshal([]byte(out), &s) == nil {
		out = s // the answer as the JSON string it came in
	}
	for _, l := range strings.Split(out, "\n") {
		if s, ok := strings.CutPrefix(strings.TrimSpace(l), "Summary:"); ok && strings.TrimSpace(s) != "" {
			return firstLine(strings.TrimSpace(s), 200)
		}
	}
	return title
}

// open tells whether a call has not told its end.
func open(tc *ToolCall) bool {
	return tc != nil && (tc.Status == "pending" || tc.Status == "in_progress" || tc.Status == "")
}

// endOpen ends the call id, a row or a sub-agent's step, if it is open.
func (c *Conv) endOpen(id, why string) {
	if id == "" {
		return
	}
	end := func(tc *ToolCall) {
		if open(tc) {
			tc.Status, tc.Ended = "completed", why
		}
	}
	if i, ok := c.tools[id]; ok {
		end(c.items[i].Tool)
		return
	}
	if p := c.steps[id]; p != "" {
		if i, ok := c.tools[p]; ok && c.items[i].Sub != nil {
			for _, s := range c.items[i].Sub.Steps {
				if s.ID == id {
					end(s)
				}
			}
		}
	}
}

// endTurnTools ends what the turn left open: its own calls, and a workflow
// run's steps (a sub-agent's go on with it; settleSubagents ends those).
func (c *Conv) endTurnTools() { endTurnTools(c.items) }

func endTurnTools(items []Item) {
	for i := range items {
		it := &items[i]
		if it.Kind == "tool" && open(it.Tool) {
			it.Tool.Status, it.Tool.Ended = "completed", "turn"
		}
		if it.Sub != nil && it.Sub.Workflow {
			for _, s := range it.Sub.Steps {
				if open(s) {
					s.Status, s.Ended = "completed", "turn"
				}
			}
		}
	}
}
