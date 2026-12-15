package acptest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/mcpbus"
)

// Step is one step of a fake agent's script, given in the prompt as a line
//
//	mcp [{"tool": "send_message", "args": {"to": "bob", "text": "hi"}}, ...]
//
// Tool calls a tool of the session's MCP server named Server (default
// "paddock"); Write writes a file through the client (fs/write_text_file)
// as an edit tool call with the file's location; Subagent reports a
// Claude-Code-style sub-agent tool call (rawInput.subagent_type) that
// completes with Result; Say streams a message. Each step's outcome is
// said as "<tool>: <text>".
type Step struct {
	Tool     string          `json:"tool,omitempty"`
	Server   string          `json:"server,omitempty"`
	Args     json.RawMessage `json:"args,omitempty"`
	Write    string          `json:"write,omitempty"`
	Content  string          `json:"content,omitempty"`
	Subagent string          `json:"subagent,omitempty"`
	Result   string          `json:"result,omitempty"`
	// Inner is a tool the sub-agent runs before it ends (its call linked to
	// the sub-agent's by _meta.claudeCode.parentToolUseId, its end not, as
	// Claude Code's adapter sends them), and Says what it says then
	// (subagent_update).
	Inner string `json:"inner,omitempty"`
	Says  string `json:"says,omitempty"`
	Say   string `json:"say,omitempty"`
	// Tools lists the tools of that MCP server (said as "tools: a,b,…"):
	// the list the agent was first given, as a program that does not ask
	// again does; with Relist it asks the server again first.
	Tools  string `json:"tools,omitempty"`
	Relist bool   `json:"relist,omitempty"`
	// Perm asks permission for a tool call (said as "perm: <option id>"
	// or "perm: cancelled"); Ask sends an elicitation/create form (said as
	// "ask: <action> <content JSON>").
	Perm *Perm           `json:"perm,omitempty"`
	Ask  json.RawMessage `json:"ask,omitempty"`
	// If / Unless run the step only when a file (relative to the session
	// directory) exists / does not exist.
	If     string `json:"if,omitempty"`
	Unless string `json:"unless,omitempty"`
}

func (st Step) runs(cwd string) bool {
	exists := func(p string) bool { _, err := os.Stat(filepath.Join(cwd, p)); return err == nil }
	return (st.If == "" || exists(st.If)) && (st.Unless == "" || !exists(st.Unless))
}

// Perm is a permission request: the tool call is announced first
// (tool_call update with Kind, Paths as locations, Input as rawInput and
// Tool as _meta.claudeCode.toolName), then requested with only its id,
// title and input, as claude-agent-acp does. Options default to allow
// once / always / reject.
type Perm struct {
	Title   string                 `json:"title,omitempty"`
	Kind    string                 `json:"kind,omitempty"`
	Tool    string                 `json:"tool,omitempty"`
	Input   json.RawMessage        `json:"input,omitempty"`
	Paths   []string               `json:"paths,omitempty"`
	Options []acp.PermissionOption `json:"options,omitempty"`
	// Bare skips the tool_call update (the request carries kind itself).
	Bare bool `json:"bare,omitempty"`
}

// Script renders steps as the prompt line the fake agent runs.
func Script(steps ...Step) string {
	b, _ := json.Marshal(steps)
	return "mcp " + string(b)
}

// findScript finds the last script line (earlier ones may be quoted
// history, e.g. a fork's transcript).
func findScript(text string) ([]Step, bool) {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "mcp [") {
			continue
		}
		var steps []Step
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "mcp ")), &steps) == nil {
			return steps, true
		}
	}
	return nil, false
}

type mcpClient = mcpbus.Client

func (a *agent) client(ctx context.Context, sid, name string) (*mcpbus.Client, error) {
	if name == "" {
		name = "paddock"
	}
	a.mu.Lock()
	c := a.clients[sid+"/"+name]
	servers := a.mcp[sid]
	a.mu.Unlock()
	if c != nil {
		return c, nil
	}
	for _, s := range servers {
		if s.Name != name || s.Command == "" {
			continue
		}
		var env []string
		for _, e := range s.Env {
			env = append(env, e.Name+"="+e.Value)
		}
		c, err := mcpbus.Dial(ctx, s.Command, s.Args, env)
		if err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.clients[sid+"/"+name] = c
		a.mu.Unlock()
		return c, nil
	}
	return nil, fmt.Errorf("no MCP server %q in this session", name)
}

func (a *agent) runScript(ctx context.Context, sid, cwd string, steps []Step) (any, error) {
	for i, st := range steps {
		id := fmt.Sprintf("s%d-%d", a.nextN(), i)
		if !st.runs(cwd) {
			continue
		}
		switch {
		case st.Say != "":
			a.say(sid, st.Say+"\n")
		case st.Perm != nil:
			p := st.Perm
			tc := map[string]any{"toolCallId": id, "title": p.Title}
			full := map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": p.Title, "kind": p.Kind, "status": "pending"}
			if len(p.Input) > 0 {
				tc["rawInput"] = p.Input
				full["rawInput"] = p.Input
			}
			if p.Tool != "" {
				full["_meta"] = map[string]any{"claudeCode": map[string]any{"toolName": p.Tool}}
			}
			var locs []any
			for _, x := range p.Paths {
				locs = append(locs, map[string]any{"path": x})
			}
			if locs != nil {
				full["locations"] = locs
			}
			if p.Bare {
				tc["kind"] = p.Kind
				if locs != nil {
					tc["locations"] = locs
				}
			} else {
				a.update(sid, full)
			}
			opts := p.Options
			if opts == nil {
				opts = []acp.PermissionOption{{OptionID: "yes", Name: "Allow", Kind: acp.AllowOnce},
					{OptionID: "always", Name: "Always allow", Kind: acp.AllowAlways}, {OptionID: "no", Name: "Reject", Kind: acp.RejectOnce}}
			}
			var perm acp.RequestPermissionResponse
			err := a.conn.Call(ctx, "session/request_permission", map[string]any{"sessionId": sid, "toolCall": tc, "options": opts}, &perm)
			out := perm.Outcome.OptionID
			if err != nil {
				out = "error " + err.Error()
			} else if perm.Outcome.Outcome != "selected" {
				out = perm.Outcome.Outcome
			}
			a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
			a.say(sid, "perm: "+out+"\n")
		case len(st.Ask) > 0:
			var req map[string]any
			_ = json.Unmarshal(st.Ask, &req)
			req["sessionId"] = sid
			if req["mode"] == nil {
				req["mode"] = "form"
			}
			var res json.RawMessage
			err := a.conn.Call(ctx, "elicitation/create", req, &res)
			if err != nil {
				a.say(sid, "ask: error "+err.Error()+"\n")
			} else {
				var r struct {
					Action  string          `json:"action"`
					Content json.RawMessage `json:"content"`
				}
				_ = json.Unmarshal(res, &r)
				a.say(sid, "ask: "+r.Action+" "+string(r.Content)+"\n")
			}
		case st.Write != "":
			path := filepath.Join(cwd, st.Write)
			a.update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Write " + st.Write, "kind": "edit",
				"status": "in_progress", "locations": []any{map[string]any{"path": path}}, "rawInput": map[string]any{"file_path": path}})
			err := a.conn.Call(ctx, "fs/write_text_file", acp.WriteTextFileRequest{SessionID: sid, Path: path, Content: st.Content}, nil)
			status := "completed"
			if err != nil {
				status = "failed"
			}
			a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status,
				"content": []any{map[string]any{"type": "diff", "path": path, "newText": st.Content}}})
			a.say(sid, fmt.Sprintf("write: %s %v\n", st.Write, err))
		case st.Subagent != "":
			a.update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": st.Subagent, "kind": "think",
				"status": "in_progress", "rawInput": map[string]any{"subagent_type": "Explore", "description": st.Subagent, "prompt": st.Subagent}})
			if st.Inner != "" {
				a.update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id + "-in", "title": st.Inner, "kind": "read", "status": "in_progress",
					"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Read", "parentToolUseId": id}}})
				a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id + "-in", "status": "completed",
					"content": []any{map[string]any{"type": "content", "content": acp.TextBlock("inner output")}}})
			}
			if st.Says != "" {
				a.update(sid, map[string]any{"sessionUpdate": acp.UpdateSubagent, "toolCallId": id, "message": st.Says})
			}
			a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": acp.TextBlock(st.Result)}}})
			a.say(sid, "subagent: "+st.Result+"\n")
		case st.Tools != "":
			c, err := a.client(ctx, sid, st.Tools)
			if err == nil && st.Relist {
				err = c.ListTools(ctx)
			}
			if err != nil {
				a.say(sid, "tools: error "+err.Error()+"\n")
				break
			}
			var names []string
			for _, t := range c.Tools {
				names = append(names, t.Name)
			}
			a.say(sid, "tools: "+strings.Join(names, ",")+"\n")
		case st.Tool != "":
			args := st.Args
			if len(args) == 0 {
				args = json.RawMessage("{}")
			}
			a.update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "paddock." + st.Tool, "kind": "other",
				"status": "in_progress", "rawInput": args})
			c, err := a.client(ctx, sid, st.Server)
			var text string
			status := "completed"
			if err == nil {
				var r mcpbus.Result
				r, err = c.Call(ctx, st.Tool, args)
				text = r.Joined()
				if r.IsError {
					status = "failed"
				}
			}
			if err != nil {
				text, status = "error: "+err.Error(), "failed"
			}
			a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status,
				"content": []any{map[string]any{"type": "content", "content": acp.TextBlock(text)}}})
			a.say(sid, st.Tool+": "+text+"\n")
		}
		if ctx.Err() != nil {
			return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
		}
	}
	return acp.PromptResponse{StopReason: acp.StopEndTurn}, nil
}

func (a *agent) nextN() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	return a.n
}
