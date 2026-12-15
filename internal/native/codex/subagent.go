package codex

import (
	"strings"
	"unicode/utf8"

	"paddock/internal/acp"
)

// Codex's sub-agents run in threads of their own: a collabAgentToolCall
// item (spawnAgent, wait, sendInput, ...) names them, and the notifications
// of their items carry their thread id. The spawn call is the sub-agent's
// tool call, which the conversation shows as a card (internal/subagent);
// the sub-agent's tool calls are its steps, what it says its latest message.

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// firstLine is the first non-empty line of s, cut to n characters.
func firstLine(s string, n int) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if utf8.RuneCountInString(l) > n {
				l = string([]rune(l)[:n]) + "…"
			}
			return l
		}
	}
	return ""
}

// finished is whether a sub-agent's status is its last, and whether it
// ended badly.
func finished(status string) (done, failed bool) {
	switch status {
	case "completed", "shutdown":
		return true, false
	case "errored", "notFound", "interrupted":
		return true, true
	}
	return false, false
}

// collab shows a collab tool call. A spawn is the sub-agent's call: it
// stays in progress while the agent runs (Codex ends the call once the
// agent is started) and ends with the agent, whichever collab call tells
// its end. The other calls (wait, sendInput, ...) are plain tool rows, and
// tell the agents' states too.
func (s *session) collab(it threadItem) {
	tc, ok := toolCall(it)
	if !ok {
		return
	}
	if it.Tool == "spawnAgent" {
		s.mu.Lock()
		for _, th := range it.ReceiverThreads {
			s.threads[th] = it.ID
		}
		s.mu.Unlock()
		running := tc.Status == acp.ToolCompleted && len(it.ReceiverThreads) > 0
		for _, th := range it.ReceiverThreads {
			if done, _ := finished(it.AgentsStates[th].Status); done {
				running = false
			}
		}
		if running {
			tc.Status = acp.ToolInProgress
		}
	}
	s.tool(tc)
	for th, st := range it.AgentsStates {
		s.mu.Lock()
		parent := s.threads[th]
		s.mu.Unlock()
		if done, failed := finished(st.Status); done && parent != "" && parent != it.ID {
			s.endSubagent(parent, failed, st.Message)
		}
	}
	if it.Tool == "spawnAgent" {
		// A spawn that already tells its agent ended: the call ends too.
		for _, th := range it.ReceiverThreads {
			st := it.AgentsStates[th]
			if done, failed := finished(st.Status); done {
				s.endSubagent(it.ID, failed, st.Message)
			}
		}
	}
}

// endSubagent ends the spawn call id, with the agent's last message as its
// result.
func (s *session) endSubagent(id string, failed bool, message *string) {
	s.mu.Lock()
	prev := s.items[id]
	s.mu.Unlock()
	if prev == nil || prev.Status == acp.ToolCompleted || prev.Status == acp.ToolFailed {
		return
	}
	tc := acp.ToolCall{ToolCallID: id, Status: acp.ToolCompleted}
	if failed {
		tc.Status = acp.ToolFailed
	}
	if message != nil && strings.TrimSpace(*message) != "" {
		tc.Content = []acp.ToolCallContent{textContent(strings.TrimSpace(*message))}
	}
	s.tool(tc)
}

// subagentNotify routes a notification of a sub-agent's thread into its
// card: its tool calls become the card's steps, its messages and
// reasoning its latest message. The same updates are the sub-agent's own
// conversation (agentd subagent_events.go). A thread no spawn call has named (yet) is
// left out: its items are not the conversation's.
func (s *session) subagentNotify(method, thread string, it threadItem) {
	s.mu.Lock()
	parent := s.threads[thread]
	s.mu.Unlock()
	if parent == "" || (method != "item/started" && method != "item/completed") {
		return
	}
	says := func(field, text string) {
		if text = strings.TrimSpace(text); text != "" {
			s.update(map[string]any{"sessionUpdate": acp.UpdateSubagent, "toolCallId": parent, field: text})
		}
	}
	switch it.Type {
	case "agentMessage":
		if method == "item/completed" {
			says("message", it.Text)
		}
	case "reasoning":
		if method == "item/completed" {
			// all of it: its card shows the start, its own conversation
			// (agentd subagent_events.go) the whole
			says("thought", joinParts(it.Summary))
		}
	case "userMessage", "contextCompaction", "collabAgentToolCall":
	default:
		if tc, ok := toolCall(it); ok {
			// Its own id may repeat the conversation's: it is the thread's.
			tc.ToolCallID = thread + ":" + it.ID
			tc.Meta = rawJSON(map[string]any{"paddock": map[string]any{"parentToolCallId": parent}})
			s.tool(tc)
		}
	}
}
