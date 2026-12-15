package convfold

import (
	"encoding/json"
	"strings"
	"time"
)

// AgentdSignIn is who a Claude Code home is signed in as (identity only).
type AgentdSignIn struct {
	Email   string `json:"email,omitempty"`
	Account string `json:"account,omitempty"`
	Org     string `json:"org,omitempty"`
	OrgName string `json:"org_name,omitempty"`
}

func (s *AgentdSignIn) Name() string {
	if s == nil {
		return ""
	}
	n := nonEmpty(s.Email, s.Account)
	if s.OrgName != "" && !strings.Contains(s.OrgName, s.Email) {
		n += " (" + s.OrgName + ")"
	}
	return n
}

// AgentdEvent is one event of a session's log.
type AgentdEvent struct {
	Seq     int64           `json:"seq"`
	Time    time.Time       `json:"time"`
	Session string          `json:"session"`
	Kind    string          `json:"kind"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// AgentdToolCall is an ACP tool call.
type AgentdToolCall struct {
	ToolCallID string            `json:"toolCallId"`
	Title      string            `json:"title,omitempty"`
	Kind       string            `json:"kind,omitempty"`
	Status     string            `json:"status,omitempty"`
	Content    []json.RawMessage `json:"content,omitempty"`
	Locations  []struct {
		Path string `json:"path"`
		Line int    `json:"line,omitempty"`
	} `json:"locations,omitempty"`
	RawInput  json.RawMessage `json:"rawInput,omitempty"`
	RawOutput json.RawMessage `json:"rawOutput,omitempty"`
	Meta      struct {
		ClaudeCode struct {
			ToolName string `json:"toolName"`
			Parent   string `json:"parentToolUseId"`
		} `json:"claudeCode"`
		// Paddock.Append: the update's text is more output, to add to what
		// came before (the native Codex driver streams a command's).
		// Paddock.Parent: the tool call of the sub-agent this call is a
		// step of (the native Codex driver names it; Claude's is above).
		Paddock struct {
			Append bool   `json:"append"`
			Parent string `json:"parentToolCallId"`
			// Ended: the Hub ended a call that never told its end (see
			// ToolCall.Ended).
			Ended string `json:"ended"`
		} `json:"paddock"`
	} `json:"_meta"`
}
