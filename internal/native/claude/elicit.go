package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"paddock/internal/acp"
)

// An MCP server's request for input (MCP elicitation), which Claude Code
// passes on as control_request "elicitation" (the Agent SDK's
// onElicitation; seen in Claude Code 2.1.347):
//
//	{"subtype": "elicitation", "mcp_server_name": "...", "message": "...",
//	 "mode": "form"|"url", "url": "...", "elicitation_id": "...",
//	 "requested_schema": {"type": "object", "properties": {...}}}
//
// answered {"action": "accept"|"decline"|"cancel", "content": {...}}. It is
// put to the person as a question in Paddock's queue
// (session/request_permission), its options the answers: Continue or
// Decline for a link to open or a form without fields, one option a value
// for a form of one choice (an enum or a yes/no). A longer form can't be
// put as options: it is declined, and the person told why. Claude Code
// tells the agent the server's tool was declined.
//
// request_user_dialog is answered only by a client that names the dialog
// kinds it can draw in initialize; Paddock names none, so Claude Code
// doesn't send it. One that comes anyway is answered with an empty result,
// which Claude Code settles as the dialog's default (an error would leave
// it waiting).

type elicitRequest struct {
	Server  string          `json:"mcp_server_name"`
	Message string          `json:"message"`
	Mode    string          `json:"mode"`
	URL     string          `json:"url"`
	ID      string          `json:"elicitation_id"`
	Schema  json.RawMessage `json:"requested_schema"`
}

// elicitChoice is an option of the question: its answer to Claude Code.
type elicitChoice struct {
	opt     acp.PermissionOption
	action  string
	content map[string]any
}

// elicitField is a form's one field, when it is a choice.
type elicitField struct {
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Enum        []any  `json:"enum"`
	EnumNames   []string
	OneOf       []struct {
		Const any    `json:"const"`
		Title string `json:"title"`
	} `json:"oneOf"`
}

// elicitChoices are the options a request can be answered with; nil when
// its form can't be put as options.
func elicitChoices(r elicitRequest) []elicitChoice {
	decline := elicitChoice{opt: acp.PermissionOption{OptionID: optReject, Name: "Decline", Kind: acp.RejectOnce}, action: "decline"}
	accept := func(name string, content map[string]any) elicitChoice {
		return elicitChoice{opt: acp.PermissionOption{Name: name, Kind: acp.AllowOnce}, action: "accept", content: content}
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(r.Schema, &schema)
	var out []elicitChoice
	switch {
	case r.Mode == "url":
		out = []elicitChoice{accept("I've opened it, continue", nil)}
	case len(schema.Properties) == 0:
		out = []elicitChoice{accept("Continue", map[string]any{})}
	case len(schema.Properties) == 1:
		var name string
		var f elicitField
		for k, v := range schema.Properties {
			name = k
			_ = json.Unmarshal(v, &f)
			var names struct {
				EnumNames []string `json:"enumNames"`
			}
			_ = json.Unmarshal(v, &names)
			f.EnumNames = names.EnumNames
		}
		switch {
		case f.Type == "boolean":
			out = []elicitChoice{accept("Yes", map[string]any{name: true}), accept("No", map[string]any{name: false})}
		case len(f.Enum) > 0:
			for i, v := range f.Enum {
				label := fmt.Sprint(v)
				if i < len(f.EnumNames) && f.EnumNames[i] != "" {
					label = f.EnumNames[i]
				}
				out = append(out, accept(label, map[string]any{name: v}))
			}
		case len(f.OneOf) > 0:
			for _, o := range f.OneOf {
				label := o.Title
				if label == "" {
					label = fmt.Sprint(o.Const)
				}
				out = append(out, accept(label, map[string]any{name: o.Const}))
			}
		default:
			return nil
		}
	default:
		return nil
	}
	for i := range out {
		out[i].opt.OptionID = fmt.Sprintf("answer-%d", i)
	}
	return append(out, decline)
}

// formFields names a form's fields, for the notice of one that can't be
// shown.
func formFields(schema json.RawMessage) string {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(schema, &s)
	names := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		names = append(names, k)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// elicit answers an elicitation control request by asking the person.
func (s *session) elicit(p *proc, reqID string, raw json.RawMessage) {
	var r elicitRequest
	_ = json.Unmarshal(raw, &r)
	server := r.Server
	if server == "" {
		server = "An MCP server"
	}
	choices := elicitChoices(r)
	if choices == nil {
		s.notice("warning", server+" asked for input Paddock can't show",
			"It asked for a form with the fields "+formFields(r.Schema)+"; Paddock declined it. "+strings.TrimSpace(r.Message))
		p.reply(reqID, map[string]any{"action": "decline"}, nil)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.perms[reqID] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.perms, reqID)
		delete(s.dropped, reqID)
		s.mu.Unlock()
	}()
	id := "elicitation-" + reqID
	title := strings.TrimSpace(r.Message)
	if title == "" {
		title = server + " asks for your input"
	}
	in := map[string]any{"server": r.Server, "message": r.Message}
	text := server + " asks: " + title
	if r.URL != "" {
		in["url"] = r.URL
		text += "\n\nOpen this link: " + r.URL
	}
	rawIn, _ := json.Marshal(in)
	meta, _ := json.Marshal(map[string]any{"claudeCode": map[string]any{"toolName": "Elicitation"}})
	tc := acp.ToolCall{ToolCallID: id, Title: title, Kind: "other", Status: acp.ToolPending, RawInput: rawIn, Meta: meta,
		Content: []acp.ToolCallContent{{Type: "content", Content: ptr(acp.TextBlock(text))}}}
	s.toolUpdate(acp.UpdateToolCall, tc)
	opts := make([]acp.PermissionOption, len(choices))
	for i, c := range choices {
		opts[i] = c.opt
	}
	var resp acp.RequestPermissionResponse
	err := s.a.conn.Call(ctx, "session/request_permission", acp.RequestPermissionRequest{SessionID: s.id, ToolCall: tc, Options: opts}, &resp)
	answer := map[string]any{"action": "cancel"}
	status := acp.ToolFailed
	if err == nil && resp.Outcome.Outcome == "selected" {
		for _, c := range choices {
			if c.opt.OptionID == resp.Outcome.OptionID {
				answer = map[string]any{"action": c.action}
				if c.content != nil {
					answer["content"] = c.content
				}
				if c.action == "accept" {
					status = acp.ToolCompleted
				}
			}
		}
	}
	s.toolUpdate(acp.UpdateToolCallUpdate, acp.ToolCall{ToolCallID: id, Status: status})
	s.mu.Lock()
	dropped := s.dropped[reqID]
	s.mu.Unlock()
	if !dropped {
		p.reply(reqID, answer, nil)
	}
}

func ptr[T any](v T) *T { return &v }
