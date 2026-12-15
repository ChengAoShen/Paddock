package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
)

// mode is an ACP session mode and the Codex settings behind it: approval
// policy and sandbox mode (thread/start), sandbox policy (turn/start).
type mode struct {
	name, desc string
	approval   string
	sandbox    string
	policy     string // SandboxPolicy type
	// reviewer is who answers what Codex asks (approvalsReviewer):
	// "auto_review" for its own reviewer agent, "" for the session's
	// approvals_reviewer (the person unless the settings say otherwise).
	reviewer string
}

const defaultMode = "auto"

var modeOrder = []string{"read-only", "auto", "agent", "full-access"}

var modes = map[string]mode{
	"read-only": {"Read only", "Codex can read files; edits and commands ask first", "untrusted", "read-only", "readOnly", ""},
	"auto":      {"Auto", "Codex edits and runs commands in the workspace; asks to go beyond it", "on-request", "workspace-write", "workspaceWrite", ""},
	// Codex's auto review: a reviewer agent of Codex's own decides what
	// goes beyond the workspace (Paddock's Auto; codex-acp's "agent").
	"agent":       {"Auto review", "Codex edits and runs commands in the workspace; its reviewer agent decides what goes beyond it", "on-request", "workspace-write", "workspaceWrite", "auto_review"},
	"full-access": {"Full access", "Codex runs anything without asking, outside any sandbox", "never", "danger-full-access", "dangerFullAccess", ""},
}

// session is one ACP session: a Codex thread in its own app-server.
type session struct {
	agent *agent
	id    string // the thread id
	cwd   string
	proc  *appServer

	mu        sync.Mutex
	mode      string
	modeDirty bool   // send the mode with the next turn/start
	reviewer  string // the session's approvals_reviewer (its config), for the modes without their own
	// collabKind is the collaboration mode ("default" or "plan"); collabDirty:
	// send it with the next turn/start.
	collabKind  string
	collabDirty bool
	// tier is the service tier chosen (fast mode: the model's faster
	// tier, "" standard); tierSet once fast mode was chosen.
	tier    string
	tierSet bool
	// models are the app-server's (model/list); model and effort the
	// thread's, sent with turn/start once Paddock has chosen them.
	models    []modelInfo
	model     string
	effort    string
	modelSet  bool
	effortSet bool
	announced bool                     // the commands were announced
	turn      *turn                    // the running prompt, if any
	items     map[string]*acp.ToolCall // tool calls shown, by item id
	limits    map[string]string        // rate limit windows' state last told, by name
	told      string                   // the windows last passed on (acp.UpdateRateLimits)
	total     *tokenBreakdown          // the thread's tokens as last told
	threads   map[string]string        // a sub-agent's thread id: the spawn call (item id) it belongs to

	// Commands still running, by item id, and those running in the
	// background (tasks.go); the skills, the goal as Codex last told it and
	// the review running (commands.go).
	execs        map[string]threadItem
	mcpCalls     map[string]threadItem // the MCP tool call running, by server (approvals.go)
	terms        map[string]*bgTerm
	skills       []skill
	goal         *acp.Goal
	review       string
	reviewTarget string
	reviewText   string // the review last told, until Codex says it again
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
	usage     tokenBreakdown  // tokens used so far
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

// prompt runs one turn and waits for turn/completed. A prompt that is
// one of Codex's commands runs as that command (commands.go).
func (s *session) prompt(ctx context.Context, blocks []acp.ContentBlock) (any, error) {
	input := userInput(blocks)
	if len(input) == 0 {
		return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "empty prompt"}
	}
	name, rest, isCmd := slash(blocks)
	cmd, cmdErr, hasCmd := s.turnCommand(name, rest)
	switch {
	case !isCmd:
	case cmdErr != nil:
		return nil, cmdErr
	case name == "goal" && !hasCmd:
		if err := s.goalNow(ctx, rest); err != nil {
			return nil, err
		}
		return acp.PromptResponse{StopReason: acp.StopEndTurn}, nil
	case !hasCmd:
		if in := s.skillInput(name, rest); in != nil {
			input = in
		}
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
		params["approvalsReviewer"] = cmp.Or(m.reviewer, s.reviewer, "user")
	}
	if s.modelSet && s.model != "" {
		params["model"] = s.model
	}
	if s.effortSet && s.effort != "" {
		params["effort"] = s.effort
	}
	if tier, ok := s.serviceTier(); ok {
		params["serviceTier"] = tier
	}
	collab := s.collabMode()
	if collab != nil {
		params["collaborationMode"] = collab
	}
	announce := !s.announced
	s.announced = true
	s.mu.Unlock()
	if announce {
		s.update(map[string]any{"sessionUpdate": acp.UpdateCommands, "availableCommands": s.commandList()})
		s.mu.Lock()
		g := s.goal
		s.mu.Unlock()
		if g != nil {
			s.update(map[string]any{"sessionUpdate": acp.UpdateGoal, "goal": g})
		}
	}
	method := "turn/start"
	if hasCmd {
		// Compaction and a review run as turns of their own: their
		// turn/started and turn/completed arrive like any other's. A goal's
		// turn is one Codex starts after the goal is set, if it does.
		method, params, dirty = cmd.method, cmd.params, false
	}
	defer func() {
		s.mu.Lock()
		s.turn = nil
		s.mu.Unlock()
	}()

	var res struct {
		Turn turnInfo `json:"turn"`
	}
	if err := s.server().call(ctx, method, params, &res); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if dirty && s.mode == sent {
		s.modeDirty = false // the override sticks for later turns
	}
	if collab != nil && !hasCmd && collab["mode"] == cmp.Or(s.collabKind, "default") {
		s.collabDirty = false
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
	var grace <-chan time.Time
	if cmd.goal {
		grace = time.After(goalGrace)
	}
	for {
		select {
		case <-grace: // no turn followed the goal (it is paused, or complete)
			s.mu.Lock()
			started := t.id != ""
			s.mu.Unlock()
			if !started {
				return acp.PromptResponse{StopReason: acp.StopEndTurn}, nil
			}
		case info := <-t.done:
			switch info.Status {
			case "interrupted":
				return acp.PromptResponse{StopReason: acp.StopCancelled, Usage: s.turnUsage(t)}, nil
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
				return acp.PromptResponse{StopReason: acp.StopCancelled, Usage: s.turnUsage(t)}, nil
			}
			return acp.PromptResponse{StopReason: acp.StopEndTurn, Usage: s.turnUsage(t)}, nil
		case <-reqDone: // the client gave up on the request: stop the turn
			reqDone = nil
			s.cancel()
		case <-s.server().conn.Done():
			return nil, s.server().exitError()
		}
	}
}

// steer adds input to the running turn (turn/steer). Codex refuses it
// when no turn is active or the turn is no longer the expected one: the
// input was not taken then, and the client is told to prompt.
func (s *session) steer(ctx context.Context, blocks []acp.ContentBlock) (any, error) {
	input := userInput(blocks)
	if len(input) == 0 {
		return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "empty prompt"}
	}
	idle := acp.SteeringResponse{Outcome: acp.SteerPromptRequired, Reason: "noRunningTurn"}
	s.mu.Lock()
	id := ""
	if t := s.turn; t != nil && !t.cancelled {
		id = t.id
	}
	s.mu.Unlock()
	if id == "" {
		return idle, nil
	}
	params := map[string]any{"threadId": s.id, "input": input, "expectedTurnId": id}
	if err := s.server().call(ctx, "turn/steer", params, nil); err != nil {
		return idle, nil
	}
	return acp.SteeringResponse{Outcome: acp.SteerInjected}, nil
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
		TurnID string          `json:"turnId"`
		ItemID string          `json:"itemId"`
		Delta  string          `json:"delta"`
		Item   threadItem      `json:"item"`
		Turn   turnInfo        `json:"turn"`
		Plan   []planStep      `json:"plan"`
		Usage  *tokenUsage     `json:"tokenUsage"`
		Error  *turnError      `json:"error"`
		Retry  bool            `json:"willRetry"`
		Index  int             `json:"summaryIndex"`
		Limits *rateLimits     `json:"rateLimits"`
		Thread string          `json:"threadId"`
		Goal   json.RawMessage `json:"goal"`
		// warning; configWarning and deprecationNotice
		Message string `json:"message"`
		Summary string `json:"summary"`
		Details string `json:"details"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return
	}
	if p.Thread != "" && p.Thread != s.id {
		s.subagentNotify(method, p.Thread, p.Item)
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
		s.detach() // what still runs now runs in the background
		if t := s.current(p.Turn.ID); t != nil {
			select {
			case t.done <- p.Turn:
			default:
			}
		}
	case "item/agentMessage/delta", "item/plan/delta":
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
		s.termOutput(p.ItemID, p.Delta)
		if p.ItemID != "" && p.Delta != "" {
			s.update(struct {
				Kind string `json:"sessionUpdate"`
				acp.ToolCall
			}{acp.UpdateToolCallUpdate, acp.ToolCall{ToolCallID: p.ItemID, Content: []acp.ToolCallContent{textContent(p.Delta)}, Meta: appendMeta}})
		}
	case "item/started":
		s.noteExec(method, p.Item)
		s.noteMCP(method, p.Item)
		if p.Item.Type == "enteredReviewMode" {
			s.reviewItem(p.Item, false)
		} else if p.Item.Type == "contextCompaction" {
			s.update(map[string]any{"sessionUpdate": acp.UpdateCompaction, "status": "started"})
		} else if p.Item.Type == "collabAgentToolCall" {
			s.collab(p.Item)
		} else if tc, ok := toolCall(p.Item); ok {
			s.tool(tc)
		}
	case "item/completed":
		s.noteExec(method, p.Item)
		s.noteMCP(method, p.Item)
		switch p.Item.Type {
		case "enteredReviewMode":
		case "exitedReviewMode":
			s.reviewItem(p.Item, true)
		case "agentMessage":
			if !s.streamed(p.Item.ID) && !s.reviewEcho(p.Item.Text) {
				s.text(acp.UpdateAgentMessage, p.Item.Text)
			}
		case "plan":
			// the plan Codex proposes in its plan collaboration mode
			if !s.streamed(p.Item.ID) {
				s.text(acp.UpdateAgentMessage, p.Item.Text)
			}
		case "reasoning":
			if !s.streamed(p.Item.ID) {
				s.text(acp.UpdateAgentThought, joinParts(p.Item.Summary))
			}
		case "contextCompaction":
			s.update(map[string]any{"sessionUpdate": acp.UpdateCompaction, "status": "completed"})
		case "collabAgentToolCall":
			s.collab(p.Item)
		default:
			if tc, ok := toolCall(p.Item); ok {
				s.tool(tc)
			}
		}
	case "thread/goal/updated":
		s.goalChanged(p.Goal)
	case "thread/goal/cleared":
		s.goalChanged(nil)
	case "turn/plan/updated":
		s.update(map[string]any{"sessionUpdate": acp.UpdatePlan, "entries": planEntries(p.Plan)})
	case "thread/tokenUsage/updated":
		if u := p.Usage; u != nil {
			s.countTokens(*u)
			if u.ModelContextWindow != nil {
				s.update(map[string]any{"sessionUpdate": acp.UpdateUsage, "used": u.Last.TotalTokens, "size": *u.ModelContextWindow})
			}
		}
	case "account/rateLimits/updated":
		if p.Limits != nil {
			s.rateLimited("primary", p.Limits.Primary)
			s.rateLimited("secondary", p.Limits.Secondary)
			s.tellLimits(p.Limits)
		}
	case "warning":
		// Codex's word about the session (a model it has no metadata for,
		// a fallback of transport): a notice, not the agent's reply.
		if m := strings.TrimSpace(p.Message); m != "" {
			s.notice("warning", m, "")
		}
	case "configWarning", "deprecationNotice":
		if m := strings.TrimSpace(p.Summary); m != "" {
			s.notice("warning", m, strings.TrimSpace(p.Details))
		}
	case "error":
		if p.Error == nil {
			break
		}
		if p.Retry {
			// Codex goes on by itself: told, not the turn's error.
			s.notice("warning", "Retrying the request", p.Error.Message)
		} else if t := s.current(p.TurnID); t != nil {
			s.mu.Lock()
			t.errMsg = p.Error.Message
			s.mu.Unlock()
		}
	}
}

// countTokens adds what the thread used since it last told to the running
// turn: the growth of its total, or the last request alone the first time
// (a resumed thread's total counts the turns before).
func (s *session) countTokens(u tokenUsage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := u.Last
	if p := s.total; p != nil {
		d = tokenBreakdown{TotalTokens: u.Total.TotalTokens - p.TotalTokens, InputTokens: u.Total.InputTokens - p.InputTokens,
			CachedInputTokens: u.Total.CachedInputTokens - p.CachedInputTokens, OutputTokens: u.Total.OutputTokens - p.OutputTokens,
			ReasoningOutputTokens: u.Total.ReasoningOutputTokens - p.ReasoningOutputTokens}
	}
	total := u.Total
	s.total = &total
	if t := s.turn; t != nil && d.TotalTokens > 0 {
		t.usage.TotalTokens += d.TotalTokens
		t.usage.InputTokens += d.InputTokens
		t.usage.CachedInputTokens += d.CachedInputTokens
		t.usage.OutputTokens += d.OutputTokens
		t.usage.ReasoningOutputTokens += d.ReasoningOutputTokens
	}
}

// turnUsage is what turn t used, nil when Codex told nothing.
func (s *session) turnUsage(t *turn) *acp.PromptUsage {
	s.mu.Lock()
	u := t.usage
	s.mu.Unlock()
	if u.TotalTokens == 0 {
		return nil
	}
	return &acp.PromptUsage{TotalTokens: u.TotalTokens, InputTokens: u.InputTokens - u.CachedInputTokens, OutputTokens: u.OutputTokens,
		ThoughtTokens: u.ReasoningOutputTokens, CachedReadTokens: u.CachedInputTokens}
}

// notice sends an ACP notice: something to tell the user that is not
// part of the conversation.
func (s *session) notice(severity, title, description string) {
	u := map[string]any{"sessionUpdate": acp.UpdateNotice, "severity": severity, "title": title}
	if description != "" {
		u["description"] = description
	}
	s.update(u)
}

// tellLimits passes the account's windows on to Paddock (its fallback when
// the vendor's usage endpoint tells nothing), when they changed.
func (s *session) tellLimits(l *rateLimits) {
	var out []map[string]any
	for _, w := range []struct {
		name string
		w    *rateLimitWindow
	}{{"primary", l.Primary}, {"secondary", l.Secondary}} {
		if w.w == nil {
			continue
		}
		x := map[string]any{"name": w.name, "usedPercent": w.w.UsedPercent}
		if w.w.WindowMins != nil {
			x["minutes"] = *w.w.WindowMins
		}
		if w.w.ResetsAt != nil {
			x["resetsAt"] = *w.w.ResetsAt
		}
		if w.w.UsedPercent >= 100 {
			x["status"] = "rejected"
		}
		out = append(out, x)
	}
	if len(out) == 0 {
		return
	}
	key := fmt.Sprint(out)
	s.mu.Lock()
	same := s.told == key
	s.told = key
	s.mu.Unlock()
	if !same {
		s.update(map[string]any{"sessionUpdate": acp.UpdateRateLimits, "limits": out})
	}
}

// limitWarn is how full a rate limit window is when it is worth telling.
const limitWarn = 90

// rateLimited tells a rate limit window that is nearly or fully used as
// a notice, once per state: Codex reports the windows with every reply.
func (s *session) rateLimited(name string, w *rateLimitWindow) {
	if w == nil {
		return
	}
	state := ""
	switch {
	case w.UsedPercent >= 100:
		state = "reached"
	case w.UsedPercent >= limitWarn:
		state = "warning"
	}
	s.mu.Lock()
	if s.limits == nil {
		s.limits = map[string]string{}
	}
	same := s.limits[name] == state
	s.limits[name] = state
	s.mu.Unlock()
	if same || state == "" {
		return
	}
	desc := fmt.Sprintf("%.0f%% used", w.UsedPercent)
	if w.WindowMins != nil && *w.WindowMins > 0 {
		desc = fmt.Sprintf("%.0f%% of the %s limit used", w.UsedPercent, windowText(*w.WindowMins))
	}
	if w.ResetsAt != nil && *w.ResetsAt > 0 {
		desc += " · resets " + acp.ResetText(time.Unix(*w.ResetsAt, 0))
	}
	if state == "reached" {
		s.notice("error", "Rate limit reached", desc)
	} else {
		s.notice("warning", "Rate limit warning", desc)
	}
}

// windowText names a rate limit window by its length: "5h", "weekly".
func windowText(mins int64) string {
	switch {
	case mins >= 7*24*60 && mins%(7*24*60) == 0:
		if mins == 7*24*60 {
			return "weekly"
		}
		return fmt.Sprintf("%d-week", mins/(7*24*60))
	case mins >= 24*60 && mins%(24*60) == 0:
		if mins == 24*60 {
			return "daily"
		}
		return fmt.Sprintf("%d-day", mins/(24*60))
	case mins%60 == 0:
		return fmt.Sprintf("%dh", mins/60)
	}
	return fmt.Sprintf("%dm", mins)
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
			case "contextCompaction":
				s.update(map[string]any{"sessionUpdate": acp.UpdateCompaction, "status": "completed"})
			case "collabAgentToolCall":
				s.collab(it)
			default:
				if tc, ok := toolCall(it); ok {
					s.tool(tc)
				}
			}
		}
	}
}
