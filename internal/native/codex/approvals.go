package codex

import (
	"context"
	"encoding/json"
	"strings"

	"paddock/internal/acp"
)

// Permission option ids offered to the client.
const (
	optAllow  = "allow"
	optAlways = "always"
	optReject = "reject"
)

// serverRequest answers what the app-server asks: approvals become
// session/request_permission, questions become elicitation/create.
func (s *session) serverRequest(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "item/commandExecution/requestApproval":
		var p struct {
			ItemID  string  `json:"itemId"`
			Command *string `json:"command"`
			Cwd     *string `json:"cwd"`
			Reason  *string `json:"reason"`
			Kind    string  `json:"kind"`
		}
		_ = json.Unmarshal(params, &p)
		def := acp.ToolCall{ToolCallID: p.ItemID, Kind: "execute", Title: "Run command"}
		if p.Command != nil {
			def.Title = runTitle(*p.Command)
			def.RawInput = rawJSON(map[string]any{"command": *p.Command, "cwd": p.Cwd, "reason": p.Reason})
		}
		tc := s.known(p.ItemID, def)
		opt := s.ask(ctx, tc, p.Reason, p.Kind != "humanCommand")
		return map[string]any{"decision": decision(opt)}, nil
	case "item/fileChange/requestApproval":
		var p struct {
			ItemID string  `json:"itemId"`
			Reason *string `json:"reason"`
		}
		_ = json.Unmarshal(params, &p)
		tc := s.known(p.ItemID, acp.ToolCall{ToolCallID: p.ItemID, Kind: "edit", Title: "Edit files"})
		return map[string]any{"decision": decision(s.ask(ctx, tc, p.Reason, true))}, nil
	case "item/permissions/requestApproval":
		var p struct {
			ItemID      string          `json:"itemId"`
			Reason      *string         `json:"reason"`
			Permissions json.RawMessage `json:"permissions"`
		}
		_ = json.Unmarshal(params, &p)
		tc := s.known(p.ItemID, acp.ToolCall{ToolCallID: p.ItemID, Kind: "other", Title: "Grant extra permissions"})
		tc.RawInput = p.Permissions
		switch s.ask(ctx, tc, p.Reason, true) {
		case optAllow:
			return map[string]any{"permissions": p.Permissions, "scope": "turn"}, nil
		case optAlways:
			return map[string]any{"permissions": p.Permissions, "scope": "session"}, nil
		}
		return map[string]any{"permissions": map[string]any{}}, nil
	case "execCommandApproval", "applyPatchApproval": // v1 API, for older servers
		var p struct {
			CallID  string   `json:"callId"`
			Command []string `json:"command"`
			Reason  *string  `json:"reason"`
		}
		_ = json.Unmarshal(params, &p)
		tc := acp.ToolCall{ToolCallID: p.CallID, Kind: "edit", Title: "Edit files"}
		if method == "execCommandApproval" {
			cmd := strings.Join(p.Command, " ")
			tc = acp.ToolCall{ToolCallID: p.CallID, Kind: "execute", Title: runTitle(cmd), RawInput: rawJSON(map[string]any{"command": cmd})}
		}
		tc = s.known(p.CallID, tc)
		var d any
		switch s.ask(ctx, tc, p.Reason, true) {
		case optAllow:
			d = "approved"
		case optAlways:
			d = "approved_for_session"
		case optReject:
			d = map[string]any{"denied": map[string]any{"rejection": "The user declined."}}
		default:
			d = "abort"
		}
		return map[string]any{"decision": d}, nil
	case "mcpServer/elicitation/request":
		return s.mcpElicit(ctx, params), nil
	case "item/tool/requestUserInput":
		return s.userInput(ctx, params), nil
	}
	return nil, &acp.RPCError{Code: acp.CodeMethodNotFound, Message: "paddock does not handle " + method}
}

// known is the tool call already shown for item, or def (shown now, so the
// permission prompt has something to attach to).
func (s *session) known(item string, def acp.ToolCall) acp.ToolCall {
	s.mu.Lock()
	tc, ok := s.items[item]
	s.mu.Unlock()
	if ok {
		return *tc
	}
	def.Status = acp.ToolPending
	s.tool(def)
	return def
}

// ask puts a permission request to the client and returns the chosen
// option id, "" when the prompt was cancelled. always offers "allow for
// the session"; reason, when the call has no input to show, becomes it.
func (s *session) ask(ctx context.Context, tc acp.ToolCall, reason *string, always bool) string {
	tc.Status = acp.ToolPending
	if reason != nil && *reason != "" && len(tc.RawInput) == 0 {
		tc.RawInput = rawJSON(map[string]any{"reason": *reason})
	}
	opts := []acp.PermissionOption{{OptionID: optAllow, Name: "Allow", Kind: acp.AllowOnce}}
	if always {
		opts = append(opts, acp.PermissionOption{OptionID: optAlways, Name: "Always allow this session", Kind: acp.AllowAlways})
	}
	opts = append(opts, acp.PermissionOption{OptionID: optReject, Name: "Reject", Kind: acp.RejectOnce})
	// Ends with the turn, so a prompt left open when it stops goes away.
	if t := s.current(""); t != nil {
		var stop context.CancelFunc
		ctx, stop = mergeCtx(ctx, t.ctx)
		defer stop()
	}
	var res acp.RequestPermissionResponse
	err := s.agent.conn.Call(ctx, "session/request_permission", acp.RequestPermissionRequest{SessionID: s.id, ToolCall: tc, Options: opts}, &res)
	if err != nil || res.Outcome.Outcome != "selected" {
		return ""
	}
	return res.Outcome.OptionID
}

// decision is the v2 approval decision for a chosen option.
func decision(opt string) string {
	switch opt {
	case optAllow:
		return "accept"
	case optAlways:
		return "acceptForSession"
	case optReject:
		return "decline"
	}
	return "cancel"
}

// mcpElicit forwards an MCP server's elicitation; without a client that
// renders forms it is declined.
func (s *session) mcpElicit(ctx context.Context, params json.RawMessage) any {
	var p struct {
		ServerName      string          `json:"serverName"`
		Mode            string          `json:"mode"`
		Message         string          `json:"message"`
		RequestedSchema json.RawMessage `json:"requestedSchema"`
		URL             string          `json:"url"`
		ElicitationID   string          `json:"elicitationId"`
		Meta            json.RawMessage `json:"_meta"`
	}
	_ = json.Unmarshal(params, &p)
	if approval, persist := mcpApproval(p.Meta); approval {
		return s.mcpToolApproval(ctx, p.ServerName, p.Message, persist)
	}
	decline := map[string]any{"action": "decline", "content": nil, "_meta": nil}
	if (p.Mode != "form" && p.Mode != "url") || !s.agent.elicitation() {
		return decline
	}
	req := map[string]any{"sessionId": s.id, "mode": p.Mode, "message": p.Message}
	if p.Mode == "form" {
		req["requestedSchema"] = p.RequestedSchema
	} else {
		req["url"], req["elicitationId"] = p.URL, p.ElicitationID
	}
	var res acp.ElicitationResponse
	if err := s.agent.conn.Call(ctx, "elicitation/create", req, &res); err != nil {
		return map[string]any{"action": "cancel", "content": nil, "_meta": nil}
	}
	out := map[string]any{"action": res.Action, "content": nil, "_meta": nil}
	if res.Action == "accept" && res.Content != nil {
		out["content"] = res.Content
	}
	return out
}

// mcpApproval reads an elicitation's _meta: Codex asks whether to run an
// MCP tool as an elicitation whose _meta.codex_approval_kind is
// "mcp_tool_call", and says in _meta.persist whether "allow for the
// session" may be answered.
func mcpApproval(raw json.RawMessage) (approval, session bool) {
	var m struct {
		Kind    string `json:"codex_approval_kind"`
		Persist any    `json:"persist"`
	}
	if json.Unmarshal(raw, &m) != nil || m.Kind != "mcp_tool_call" {
		return false, false
	}
	switch v := m.Persist.(type) {
	case string:
		session = v == "session"
	case []any:
		for _, x := range v {
			session = session || x == "session"
		}
	}
	return true, session
}

// mcpToolApproval asks the client whether an MCP tool runs, as a
// permission request for the tool call Codex started (its server, tool
// and arguments, _meta.is_mcp_tool_call), as the Codex adapter asks it: so
// that Paddock tells an MCP tool's call from a command, and its own
// `paddock` tools from any other server's.
func (s *session) mcpToolApproval(ctx context.Context, server, message string, persist bool) any {
	s.mu.Lock()
	it, ok := s.mcpCalls[server]
	s.mu.Unlock()
	tc := acp.ToolCall{ToolCallID: it.ID, Kind: "other", Title: server + ": " + it.Tool}
	if !ok || it.ID == "" {
		tc = acp.ToolCall{ToolCallID: "mcp-approval-" + server, Kind: "other", Title: message}
	}
	args := it.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	tc.RawInput = rawJSON(map[string]any{"server": server, "tool": it.Tool, "arguments": args})
	tc.Meta = rawJSON(map[string]any{"is_mcp_tool_call": true})
	tc.Status = acp.ToolPending
	opts := []acp.PermissionOption{{OptionID: optAllow, Name: "Allow", Kind: acp.AllowOnce}}
	if persist {
		opts = append(opts, acp.PermissionOption{OptionID: optAlways, Name: "Allow for this session", Kind: acp.AllowAlways})
	}
	opts = append(opts, acp.PermissionOption{OptionID: optReject, Name: "Cancel", Kind: acp.RejectOnce})
	if t := s.current(""); t != nil {
		var stop context.CancelFunc
		ctx, stop = mergeCtx(ctx, t.ctx)
		defer stop()
	}
	var res acp.RequestPermissionResponse
	err := s.agent.conn.Call(ctx, "session/request_permission", acp.RequestPermissionRequest{SessionID: s.id, ToolCall: tc, Options: opts}, &res)
	switch {
	case err != nil || res.Outcome.Outcome != "selected":
	case res.Outcome.OptionID == optAllow:
		return map[string]any{"action": "accept", "content": nil, "_meta": nil}
	case res.Outcome.OptionID == optAlways && persist:
		return map[string]any{"action": "accept", "content": nil, "_meta": map[string]any{"persist": "session"}}
	}
	return map[string]any{"action": "cancel", "content": nil, "_meta": nil}
}

// noteMCP keeps the MCP tool call each server is running, which Codex's
// approval of it (an elicitation naming the server alone) belongs to.
func (s *session) noteMCP(method string, it threadItem) {
	if it.Type != "mcpToolCall" || it.Server == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mcpCalls == nil {
		s.mcpCalls = map[string]threadItem{}
	}
	if method == "item/started" {
		s.mcpCalls[it.Server] = it
	} else if s.mcpCalls[it.Server].ID == it.ID {
		delete(s.mcpCalls, it.Server)
	}
}

// userInput asks the user the request_user_input tool's questions as one
// form; unanswered (or no form support) it returns no answers.
func (s *session) userInput(ctx context.Context, params json.RawMessage) any {
	var p struct {
		Questions []struct {
			ID       string `json:"id"`
			Header   string `json:"header"`
			Question string `json:"question"`
			IsOther  bool   `json:"isOther"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(params, &p)
	answers := map[string]any{}
	if len(p.Questions) == 0 || !s.agent.elicitation() {
		return map[string]any{"answers": answers}
	}
	props := map[string]any{}
	var order []string
	for _, q := range p.Questions {
		prop := map[string]any{"type": "string", "title": q.Header, "description": q.Question}
		if len(q.Options) > 0 && !q.IsOther {
			var one []any
			for _, o := range q.Options {
				one = append(one, map[string]any{"const": o.Label, "title": o.Label, "description": o.Description})
			}
			prop["oneOf"] = one
		}
		props[q.ID] = prop
		order = append(order, q.ID)
	}
	req := map[string]any{"sessionId": s.id, "mode": "form", "message": p.Questions[0].Question,
		"requestedSchema": map[string]any{"type": "object", "properties": props, "required": order}}
	var res acp.ElicitationResponse
	if err := s.agent.conn.Call(ctx, "elicitation/create", req, &res); err == nil && res.Action == "accept" {
		for id, v := range res.Content {
			if str, ok := v.(string); ok {
				answers[id] = map[string]any{"answers": []string{str}}
			}
		}
	}
	return map[string]any{"answers": answers}
}

// mergeCtx ends when either context does.
func mergeCtx(a, b context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(a)
	stop := context.AfterFunc(b, cancel)
	return ctx, func() { stop(); cancel() }
}

func rawJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
