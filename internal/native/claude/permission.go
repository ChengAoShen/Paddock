package claude

import (
	"context"
	"encoding/json"
	"strconv"

	"paddock/internal/acp"
)

// Permission option ids.
const (
	optAllow  = "allow"
	optAlways = "always"
	optReject = "reject"
)

// permRequest is a can_use_tool control request.
type permRequest struct {
	ToolName       string            `json:"tool_name"`
	Input          json.RawMessage   `json:"input"`
	ToolUseID      string            `json:"tool_use_id"`
	Suggestions    []json.RawMessage `json:"permission_suggestions"`
	SuppressAlways bool              `json:"suppress_always_allow_rule"`
}

// canUseTool answers Claude's can_use_tool by asking the client
// (session/request_permission) and replies with Claude's PermissionResult.
func (s *session) canUseTool(p *proc, reqID string, raw json.RawMessage) {
	var r permRequest
	_ = json.Unmarshal(raw, &r)
	if len(r.Input) == 0 || string(r.Input) == "null" {
		r.Input = json.RawMessage("{}")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.perms[reqID] = cancel
	s.mu.Unlock()
	res := s.decide(ctx, r)
	cancel()
	s.mu.Lock()
	if t := s.tools[r.ToolUseID]; t != nil {
		t.asking = false
	}
	delete(s.perms, reqID)
	dropped := s.dropped[reqID]
	delete(s.dropped, reqID)
	s.mu.Unlock()
	if !dropped {
		p.reply(reqID, res, nil)
	}
}

func allow(r permRequest, input json.RawMessage, updates []json.RawMessage) map[string]any {
	m := map[string]any{"behavior": "allow", "updatedInput": input, "toolUseID": r.ToolUseID}
	if len(updates) > 0 {
		m["updatedPermissions"] = updates
	}
	return m
}

func deny(r permRequest, msg string, interrupt bool) map[string]any {
	m := map[string]any{"behavior": "deny", "message": msg, "toolUseID": r.ToolUseID}
	if interrupt {
		m["interrupt"] = true
	}
	return m
}

// decide asks the client about one tool use.
func (s *session) decide(ctx context.Context, r permRequest) map[string]any {
	if r.ToolName == "AskUserQuestion" {
		return s.askQuestions(ctx, r)
	}
	tc := s.permissionCall(r)
	var opts []acp.PermissionOption
	switch r.ToolName {
	case "ExitPlanMode":
		opts = s.planOptions()
	case "EnterPlanMode":
		opts = []acp.PermissionOption{
			{OptionID: optAllow, Name: "Yes, enter plan mode", Kind: acp.AllowOnce},
			{OptionID: optReject, Name: "No, start implementing now", Kind: acp.RejectOnce},
		}
	default:
		opts = []acp.PermissionOption{{OptionID: optAllow, Name: "Allow", Kind: acp.AllowOnce}}
		if !r.SuppressAlways {
			opts = append(opts, acp.PermissionOption{OptionID: optAlways, Name: "Always allow", Kind: acp.AllowAlways})
		}
		opts = append(opts, acp.PermissionOption{OptionID: optReject, Name: "Reject", Kind: acp.RejectOnce})
	}
	var resp acp.RequestPermissionResponse
	err := s.a.conn.Call(ctx, "session/request_permission", acp.RequestPermissionRequest{SessionID: s.id, ToolCall: tc, Options: opts}, &resp)
	if err != nil || resp.Outcome.Outcome != "selected" {
		return deny(r, "The user cancelled the tool use", true)
	}
	id := resp.Outcome.OptionID
	var res map[string]any
	switch id {
	case optAllow:
		res = allow(r, r.Input, nil)
	case optAlways:
		updates := r.Suggestions
		if len(updates) == 0 && r.ToolName != "Bash" && r.ToolName != "PowerShell" {
			// No rule offered: allow the tool for the rest of the session.
			u, _ := json.Marshal(map[string]any{"type": "addRules", "behavior": "allow", "destination": "session",
				"rules": []any{map[string]any{"toolName": r.ToolName}}})
			updates = []json.RawMessage{u}
		}
		for _, u := range updates {
			var m struct {
				Type, Mode, Destination string
			}
			if json.Unmarshal(u, &m) == nil && m.Type == "setMode" && m.Mode != "" {
				s.modeChanged(m.Mode)
			}
		}
		res = allow(r, r.Input, updates)
	case modeEdits, modeBypass, modeDefault, modeAuto:
		u, _ := json.Marshal(map[string]any{"type": "setMode", "mode": id, "destination": "session"})
		s.modeChanged(id)
		res = allow(r, r.Input, []json.RawMessage{u})
	default:
		msg := "The user refused permission to run this tool"
		if r.ToolName == "ExitPlanMode" {
			msg = "The user chose to keep planning"
		}
		return deny(r, msg, false)
	}
	if r.ToolName != "ExitPlanMode" && r.ToolName != "EnterPlanMode" {
		s.mu.Lock()
		if t := s.tools[r.ToolUseID]; t != nil {
			t.running = true
		}
		s.mu.Unlock()
		s.toolUpdate(acp.UpdateToolCallUpdate, acp.ToolCall{ToolCallID: r.ToolUseID, Status: acp.ToolInProgress})
	}
	return res
}

// planOptions are ExitPlanMode's options. Option ids are the mode to go
// on in, which agentd recognises. The mode the session had before plan
// mode comes first, so an approved plan goes back to it (as Orca does):
// Auto, which is no option otherwise, gets one of its own.
func (s *session) planOptions() []acp.PermissionOption {
	opts := []acp.PermissionOption{{OptionID: modeEdits, Name: "Yes, and auto-accept edits", Kind: acp.AllowAlways}}
	if canBypass() {
		opts = append(opts, acp.PermissionOption{OptionID: modeBypass, Name: "Yes, and bypass permissions", Kind: acp.AllowAlways})
	}
	opts = append(opts, acp.PermissionOption{OptionID: modeDefault, Name: "Yes, and manually approve edits", Kind: acp.AllowOnce})
	s.mu.Lock()
	before := s.prePlan
	s.mu.Unlock()
	if before == modeAuto {
		opts = append(opts, acp.PermissionOption{OptionID: modeAuto, Name: "Yes, and go back to Auto mode", Kind: acp.AllowAlways})
	}
	for i, o := range opts {
		if o.OptionID == before && i > 0 {
			opts = append(append([]acp.PermissionOption{o}, opts[:i]...), opts[i+1:]...)
			break
		}
	}
	return append(opts, acp.PermissionOption{OptionID: optReject, Name: "No, keep planning", Kind: acp.RejectOnce})
}

// permissionCall is the tool call a permission request is about, sent
// first as a tool_call if the client has not seen it. A call reported in
// progress waits again while the question is open.
func (s *session) permissionCall(r permRequest) acp.ToolCall {
	s.mu.Lock()
	t := s.tools[r.ToolUseID]
	if t == nil {
		t = &toolUse{name: r.ToolName}
		s.tools[r.ToolUseID] = t
	}
	t.input = r.Input
	announced, running := t.announced, t.running
	t.announced, t.running, t.asking = true, false, true
	s.mu.Unlock()
	tc := s.describe(r.ToolUseID, t)
	if !announced {
		full := tc
		full.Status = acp.ToolPending
		s.toolUpdate(acp.UpdateToolCall, full)
	} else if running {
		s.toolUpdate(acp.UpdateToolCallUpdate, acp.ToolCall{ToolCallID: r.ToolUseID, Status: acp.ToolPending})
	}
	return tc
}

// askQuestions puts AskUserQuestion's questions to the user one at a
// time, each as a permission request whose options are its answers, and
// gives Claude the answers in the tool's input.
func (s *session) askQuestions(ctx context.Context, r permRequest) map[string]any {
	var in map[string]any
	_ = json.Unmarshal(r.Input, &in)
	var q struct {
		Questions []struct {
			Question string `json:"question"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(r.Input, &q)
	base := s.permissionCall(r)
	answers := map[string]string{}
	for _, item := range q.Questions {
		opts := make([]acp.PermissionOption, 0, len(item.Options)+1)
		for i, o := range item.Options {
			opts = append(opts, acp.PermissionOption{OptionID: strconv.Itoa(i), Name: o.Label, Kind: acp.AllowOnce})
		}
		opts = append(opts, acp.PermissionOption{OptionID: optReject, Name: "Skip", Kind: acp.RejectOnce})
		tc := base
		tc.Title = item.Question
		tc.RawInput, _ = json.Marshal(map[string]any{"question": item.Question})
		var resp acp.RequestPermissionResponse
		err := s.a.conn.Call(ctx, "session/request_permission", acp.RequestPermissionRequest{SessionID: s.id, ToolCall: tc, Options: opts}, &resp)
		if err != nil || resp.Outcome.Outcome != "selected" {
			return deny(r, "The user cancelled the question", true)
		}
		i, err := strconv.Atoi(resp.Outcome.OptionID)
		if err != nil || i < 0 || i >= len(item.Options) {
			return deny(r, "The user declined to answer", false)
		}
		answers[item.Question] = item.Options[i].Label
	}
	if in == nil {
		in = map[string]any{}
	}
	in["answers"] = answers
	b, _ := json.Marshal(in)
	return allow(r, b, nil)
}
