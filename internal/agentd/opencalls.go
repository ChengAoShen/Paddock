package agentd

import (
	"encoding/json"
	"slices"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/subagent"
)

// Tool calls that never end. Claude Code's adapter shows a tool call the
// moment its permission is asked, so that the request names a call the
// client knows. For a background workflow's agents that is all it ever
// sends: their calls run outside the session's stream, no update ever
// completes them, and the conversation kept hundreds of rows "waiting".
// Nothing in such a call names its workflow (no parentToolUseId, no
// agent id in _meta). So the session keeps the calls it was told of and
// not yet told the end of, and ends them itself, with an update every
// client reads alike: status completed, _meta.paddock.ended saying why
// (the client shows "ended" rather than "done"):
//
//   - "turn": the turn ended and the call had not; the turn's own calls
//     end with it. A sub-agent's step is left to its sub-agent.
//   - "background": its permission was answered while no turn ran, or it
//     is a workflow agent's (its input names the worktree of a run a
//     Workflow call started, subagent.InRun): a background agent's call,
//     which nothing will report the end of. It ends once it may run.
//   - "parent": the sub-agent call it is a step of ended (and not by only
//     sending the sub-agent to the background).
//
// A call still waiting for its answer is never ended: its approval card
// stands as it is.

// openCall is a tool call told and not ended.
type openCall struct {
	parent   string // the sub-agent call it is a step of
	asking   int    // permission requests for it still waiting
	workflow bool   // a workflow agent's call
}

// maxRuns bounds the workflow runs kept (the latest).
const maxRuns = 64

// maxOpen bounds the calls kept open; past it new ones are not kept.
const maxOpen = 4096

// ended reasons (_meta.paddock.ended).
const (
	EndedTurn       = "turn"
	EndedBackground = "background"
	EndedParent     = "parent"
)

func callEnded(status string) bool { return status == "completed" || status == "failed" }

// callParent is the sub-agent call a tool call's _meta names.
func callParent(meta json.RawMessage) string {
	var m struct {
		ClaudeCode struct {
			Parent string `json:"parentToolUseId"`
		} `json:"claudeCode"`
		Paddock struct {
			Parent string `json:"parentToolCallId"`
		} `json:"paddock"`
	}
	if len(meta) == 0 || json.Unmarshal(meta, &m) != nil {
		return ""
	}
	if m.ClaudeCode.Parent != "" {
		return m.ClaudeCode.Parent
	}
	return m.Paddock.Parent
}

// callOutput is the text of a call's result.
func callOutput(tc acp.ToolCall) string {
	var b strings.Builder
	var s string
	if json.Unmarshal(tc.RawOutput, &s) == nil {
		b.WriteString(s)
	} else if len(tc.RawOutput) > 0 {
		var parts []struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(tc.RawOutput, &parts) == nil {
			for _, p := range parts {
				b.WriteString(p.Text)
			}
		}
	}
	for _, c := range tc.Content {
		if c.Content != nil {
			b.WriteString(c.Content.Text)
		}
	}
	return b.String()
}

// trackCall notes a tool call's update: open from its first word, ended by
// its completion. It is called before rememberCall, so s.calls still has
// what came before. The calls a finished sub-agent call leaves open end
// with it.
func (s *Session) trackCall(kind string, tc acp.ToolCall) {
	id := tc.ToolCallID
	var settle []string
	s.mu.Lock()
	if s.open == nil {
		s.open = map[string]*openCall{}
	}
	o, isOpen := s.open[id]
	switch {
	case callEnded(tc.Status):
		if isOpen {
			delete(s.open, id)
		}
		out := callOutput(tc)
		if run := subagent.WorkflowRun(out); run != "" && !slices.Contains(s.runs, run) {
			s.runs = append(s.runs, run)
			if len(s.runs) > maxRuns {
				s.runs = s.runs[1:]
			}
		}
		if !subagent.Launched(out) {
			settle = s.childrenLocked(id)
		}
	case isOpen:
		if p := callParent(tc.Meta); p != "" {
			o.parent = p
		}
	default:
		old, known := s.calls[id]
		if known && callEnded(old.Status) {
			break // an update after its end
		}
		if kind != acp.UpdateToolCall && tc.Status == "" && !known {
			break // nothing says it runs
		}
		if len(s.open) < maxOpen {
			o := &openCall{parent: callParent(tc.Meta)}
			if o.parent == "" {
				in := string(tc.RawInput)
				o.workflow = slices.ContainsFunc(s.runs, func(run string) bool { return subagent.InRun(in, run) })
			}
			s.open[id] = o
		}
	}
	s.mu.Unlock()
	s.endCalls(settle, EndedParent)
}

// childrenLocked takes out the open steps of the sub-agent call parent,
// and theirs.
func (s *Session) childrenLocked(parent string) []string {
	var out []string
	queue := []string{parent}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for id, o := range s.open {
			if o.parent == p && o.asking == 0 {
				delete(s.open, id)
				out = append(out, id)
				queue = append(queue, id)
			}
		}
	}
	return out
}

// askingCall marks a permission request for a call as waiting (d 1) or
// answered (d -1). Answered while no turn runs, or a workflow agent's, the
// call is a background agent's: nothing will end it, so it ends now.
func (s *Session) askingCall(id string, d int) {
	if id == "" {
		return
	}
	var settle []string
	s.mu.Lock()
	if o, ok := s.open[id]; ok {
		o.asking += d
		if d < 0 && o.asking <= 0 && (!s.running || o.workflow) && o.parent == "" {
			delete(s.open, id)
			settle = append([]string{id}, s.childrenLocked(id)...)
		}
	}
	s.mu.Unlock()
	s.endCalls(settle, EndedBackground)
}

// endTurnCalls ends the calls the turn leaves open: those of the turn
// itself (no parent), and the steps of those. A step whose sub-agent was
// sent to the background goes on.
func (s *Session) endTurnCalls() {
	s.mu.Lock()
	var settle []string
	for id, o := range s.open {
		if o.parent == "" && o.asking == 0 {
			delete(s.open, id)
			settle = append(settle, id)
		}
	}
	for _, id := range append([]string(nil), settle...) {
		settle = append(settle, s.childrenLocked(id)...)
	}
	s.mu.Unlock()
	s.endCalls(settle, EndedTurn)
}

// endCalls tells the end of calls nothing else will: an update with
// status completed and _meta.paddock.ended.
func (s *Session) endCalls(ids []string, why string) {
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	sid := s.Meta().ACPSession
	for _, id := range ids {
		raw, _ := json.Marshal(map[string]any{
			"sessionUpdate": acp.UpdateToolCallUpdate,
			"toolCallId":    id,
			"status":        "completed",
			"_meta":         map[string]any{"paddock": map[string]string{"ended": why}},
		})
		var u acp.SessionUpdate
		if json.Unmarshal(raw, &u) != nil || u.ToolCall == nil {
			continue
		}
		s.mu.Lock()
		if c, ok := s.calls[id]; ok {
			c.Status = "completed"
			s.calls[id] = c
		}
		s.mu.Unlock()
		s.publish(EventUpdate, acp.SessionNotification{SessionID: sid, Update: u})
	}
}
