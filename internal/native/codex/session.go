package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"paddock/internal/acp"
)

// mode is an ACP session mode and the Codex settings behind it: approval
// policy and sandbox mode (thread/start), sandbox policy (turn/start).
type mode struct {
	name, desc string
	approval   string
	sandbox    string
	policy     string // SandboxPolicy type
}

const defaultMode = "auto"

var modeOrder = []string{"read-only", "auto", "full-access"}

var modes = map[string]mode{
	"read-only":   {"Read only", "Codex can read files; edits and commands ask first", "on-request", "read-only", "readOnly"},
	"auto":        {"Auto", "Codex edits and runs commands in the workspace; asks to go beyond it", "on-request", "workspace-write", "workspaceWrite"},
	"full-access": {"Full access", "Codex runs anything without asking, outside any sandbox", "never", "danger-full-access", "dangerFullAccess"},
}

// session is one ACP session: a Codex thread in its own app-server.
type session struct {
	agent *agent
	id    string // the thread id
	cwd   string
	proc  *appServer

	mu        sync.Mutex
	mode      string
	modeDirty bool                     // send the mode with the next turn/start
	turn      *turn                    // the running prompt, if any
	items     map[string]*acp.ToolCall // tool calls shown, by item id
}

// turn is a running session/prompt.
type turn struct {
	id        string
	done      chan turnInfo // turn/completed
	ctx       context.Context
	stop      context.CancelFunc // ends pending approval prompts
	cancelled bool
	errMsg    string          // last error notification
	streamed  map[string]bool // items whose text came as deltas
}

func (s *session) modeState() *acp.SessionModeState {
	s.mu.Lock()
	cur := s.mode
	s.mu.Unlock()
	st := &acp.SessionModeState{CurrentModeID: cur}
	for _, id := range modeOrder {
		m := modes[id]
		st.AvailableModes = append(st.AvailableModes, acp.SessionMode{ID: id, Name: m.name, Description: m.desc})
	}
	return st
}

// setMode changes the mode for the next turns.
func (s *session) setMode(id string) error {
	if _, ok := modes[id]; !ok {
		return fmt.Errorf("unknown mode %q", id)
	}
	s.mu.Lock()
	s.mode, s.modeDirty = id, true
	s.mu.Unlock()
	s.update(map[string]any{"sessionUpdate": acp.UpdateCurrentMode, "currentModeId": id})
	return nil
}

// server is the session's app-server.
func (s *session) server() *appServer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc
}

// update sends a session/update.
func (s *session) update(u any) {
	_ = s.agent.conn.Notify("session/update", map[string]any{"sessionId": s.id, "update": u})
}

func (s *session) text(kind, text string) {
	if text != "" {
		s.update(map[string]any{"sessionUpdate": kind, "content": acp.TextBlock(text)})
	}
}

// tool shows a tool call: a tool_call the first time the item is seen, a
// tool_call_update after.
func (s *session) tool(tc acp.ToolCall) {
	s.mu.Lock()
	_, seen := s.items[tc.ToolCallID]
	c := tc
	s.items[tc.ToolCallID] = &c
	s.mu.Unlock()
	kind := acp.UpdateToolCall
	if seen {
		kind = acp.UpdateToolCallUpdate
	}
	s.update(struct {
		Kind string `json:"sessionUpdate"`
		acp.ToolCall
	}{kind, tc})
}

// prompt runs one turn and waits for turn/completed.
func (s *session) prompt(ctx context.Context, blocks []acp.ContentBlock) (any, error) {
	input := userInput(blocks)
	if len(input) == 0 {
		return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "empty prompt"}
	}
	tctx, stop := context.WithCancel(context.Background())
	t := &turn{done: make(chan turnInfo, 1), ctx: tctx, stop: stop, streamed: map[string]bool{}}
	defer stop()
	s.mu.Lock()
	if s.turn != nil {
		s.mu.Unlock()
		return nil, &acp.RPCError{Code: acp.CodeInvalidRequest, Message: "a prompt is already running in this session"}
	}
	s.turn = t
	params := map[string]any{"threadId": s.id, "input": input}
	dirty, sent := s.modeDirty, s.mode
	if dirty {
		m := modes[sent]
		params["approvalPolicy"] = m.approval
		params["sandboxPolicy"] = map[string]any{"type": m.policy}
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.turn = nil
		s.mu.Unlock()
	}()

	var res struct {
		Turn turnInfo `json:"turn"`
	}
	if err := s.server().call(ctx, "turn/start", params, &res); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if dirty && s.mode == sent {
		s.modeDirty = false // the override sticks for later turns
	}
	if t.id == "" {
		t.id = res.Turn.ID
	}
	cancelled := t.cancelled
	s.mu.Unlock()
	if cancelled { // cancelled before the turn had an id
		go s.interrupt(t)
	}

	reqDone := ctx.Done()
	for {
		select {
		case info := <-t.done:
			switch info.Status {
			case "interrupted":
				return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
			case "failed":
				msg := t.errMsg
				if info.Error != nil && info.Error.Message != "" {
					msg = info.Error.Message
				}
				if msg == "" {
					msg = "codex turn failed"
				}
				return nil, &acp.RPCError{Code: acp.CodeInternal, Message: msg}
			}
			s.mu.Lock()
			cancelled := t.cancelled
			s.mu.Unlock()
			if cancelled {
				return acp.PromptResponse{StopReason: acp.StopCancelled}, nil
			}
			return acp.PromptResponse{StopReason: acp.StopEndTurn}, nil
		case <-reqDone: // the client gave up on the request: stop the turn
			reqDone = nil
			s.cancel()
		case <-s.server().conn.Done():
			return nil, s.server().exitError()
		}
	}
}

// cancel interrupts the running turn, if any.
func (s *session) cancel() {
	s.mu.Lock()
	t := s.turn
	if t == nil || t.cancelled {
		s.mu.Unlock()
		return
	}
	t.cancelled = true
	known := t.id != ""
	s.mu.Unlock()
	if known {
		go s.interrupt(t)
	}
}

func (s *session) interrupt(t *turn) {
	s.mu.Lock()
	id := t.id
	s.mu.Unlock()
	_ = s.server().call(context.Background(), "turn/interrupt", map[string]any{"threadId": s.id, "turnId": id}, nil)
}

// current is the running turn if id (possibly "") may be it.
func (s *session) current(id string) *turn {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.turn
	if t == nil || (id != "" && t.id != "" && t.id != id) {
		return nil
	}
	return t
}

// serverNotify turns app-server notifications into session updates. It
// runs on the app-server read loop, in order.
func (s *session) serverNotify(method string, params json.RawMessage) {
	var p struct {
		TurnID string      `json:"turnId"`
		ItemID string      `json:"itemId"`
		Delta  string      `json:"delta"`
		Item   threadItem  `json:"item"`
		Turn   turnInfo    `json:"turn"`
		Plan   []planStep  `json:"plan"`
		Usage  *tokenUsage `json:"tokenUsage"`
		Error  *turnError  `json:"error"`
		Retry  bool        `json:"willRetry"`
		Index  int         `json:"summaryIndex"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return
	}
	switch method {
	case "turn/started":
		s.mu.Lock()
		if t := s.turn; t != nil && t.id == "" {
			t.id = p.Turn.ID
			if t.cancelled {
				go s.interrupt(t)
			}
		}
		s.mu.Unlock()
	case "turn/completed":
		if t := s.current(p.Turn.ID); t != nil {
			select {
			case t.done <- p.Turn:
			default:
			}
		}
	case "item/agentMessage/delta":
		s.markStreamed(p.ItemID)
		s.text(acp.UpdateAgentMessage, p.Delta)
	case "item/reasoning/summaryTextDelta":
		s.markStreamed(p.ItemID)
		s.text(acp.UpdateAgentThought, p.Delta)
	case "item/reasoning/summaryPartAdded":
		if p.Index > 0 {
			s.text(acp.UpdateAgentThought, "\n\n")
		}
	case "item/reasoning/textDelta":
		// Raw reasoning; shown only when no summary streams for the item.
		if !s.streamed(p.ItemID) {
			s.text(acp.UpdateAgentThought, p.Delta)
		}
	case "item/commandExecution/outputDelta":
		if p.ItemID != "" && p.Delta != "" {
			s.update(struct {
				Kind string `json:"sessionUpdate"`
				acp.ToolCall
			}{acp.UpdateToolCallUpdate, acp.ToolCall{ToolCallID: p.ItemID, Content: []acp.ToolCallContent{textContent(p.Delta)}, Meta: appendMeta}})
		}
	case "item/started":
		if tc, ok := toolCall(p.Item); ok {
			s.tool(tc)
		}
	case "item/completed":
		switch p.Item.Type {
		case "agentMessage":
			if !s.streamed(p.Item.ID) {
				s.text(acp.UpdateAgentMessage, p.Item.Text)
			}
		case "reasoning":
			if !s.streamed(p.Item.ID) {
				s.text(acp.UpdateAgentThought, joinParts(p.Item.Summary))
			}
		default:
			if tc, ok := toolCall(p.Item); ok {
				s.tool(tc)
			}
		}
	case "turn/plan/updated":
		s.update(map[string]any{"sessionUpdate": acp.UpdatePlan, "entries": planEntries(p.Plan)})
	case "thread/tokenUsage/updated":
		if u := p.Usage; u != nil && u.ModelContextWindow != nil {
			s.update(map[string]any{"sessionUpdate": acp.UpdateUsage, "used": u.Last.TotalTokens, "size": *u.ModelContextWindow})
		}
	case "error":
		if p.Error != nil && !p.Retry {
			if t := s.current(p.TurnID); t != nil {
				s.mu.Lock()
				t.errMsg = p.Error.Message
				s.mu.Unlock()
			}
		}
	}
}

func (s *session) markStreamed(item string) {
	if t := s.current(""); t != nil {
		s.mu.Lock()
		t.streamed[item] = true
		s.mu.Unlock()
	}
}

func (s *session) streamed(item string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turn != nil && s.turn.streamed[item]
}

// replay sends a resumed thread's history as session updates.
func (s *session) replay(th thread) {
	for _, t := range th.Turns {
		for _, it := range t.Items {
			switch it.Type {
			case "userMessage":
				var in []struct {
					Type, Text string
				}
				_ = json.Unmarshal(it.Content, &in)
				for _, b := range in {
					if b.Type == "text" {
						s.text(acp.UpdateUserMessage, b.Text)
					}
				}
			case "agentMessage":
				s.text(acp.UpdateAgentMessage, it.Text)
			case "reasoning":
				s.text(acp.UpdateAgentThought, joinParts(it.Summary))
			default:
				if tc, ok := toolCall(it); ok {
					s.tool(tc)
				}
			}
		}
	}
}
