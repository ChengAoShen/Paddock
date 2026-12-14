package agentd

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"paddock/internal/acp"
)

// SessionUpdate implements acp.Handler.
func (s *Session) SessionUpdate(n acp.SessionNotification) {
	if s.loading.Load() {
		return // history the agent replays is already in our log
	}
	switch n.Update.Kind {
	case acp.UpdateSessionInfo:
		// A title the agent made from a note of Paddock's ("[Paddock team]
		// You have a new message.") is not the conversation's.
		if n.Update.Title != "" && PromptTitle(n.Update.Title) != "" {
			s.mu.Lock()
			if !s.meta.TitleKept {
				s.meta.Title = n.Update.Title
			}
			s.mu.Unlock()
		}
	case acp.UpdateToolCall, acp.UpdateToolCallUpdate:
		if tc := n.Update.ToolCall; tc != nil && tc.ToolCallID != "" {
			s.trackCall(n.Update.Kind, *tc) // opencalls.go
			s.rememberCall(*tc)
			s.subagentRefused(*tc)
			for _, c := range tc.Content {
				s.keepImage(c.Content)
			}
		}
	case acp.UpdateAgentMessage:
		s.keepImage(n.Update.Content)
	case acp.UpdateUsage:
		if u := n.Update.Usage; u != nil {
			s.mu.Lock()
			s.ctxUsed, s.ctxSize = u.Used, u.Size
			s.mu.Unlock()
		}
	case acp.UpdateCommands:
		s.noteCommands(n.Update.Commands)
	case acp.UpdateAsyncTaskSpawned, acp.UpdateAsyncTaskProgress, acp.UpdateAsyncTaskState:
		s.noteTask(n.Update.Kind, n.Update.Task)
	}
	s.goalUpdate(n.Update)
	s.publish(EventUpdate, n)
	if n.Update.Kind == acp.UpdateCurrentMode && n.Update.ModeID != "" {
		s.agentModeUpdate(n.Update.ModeID)
	}
}

// TermOutput is the data of a "terminal_output" event: what an ACP
// terminal wrote since the last one, and how it ended with the last.
type TermOutput struct {
	Terminal string          `json:"terminal"`
	Output   string          `json:"output,omitempty"`
	Exit     *acp.ExitStatus `json:"exit,omitempty"`
}

// TerminalOutput implements acp.TerminalWatcher: the output of the
// agent's terminals goes in the log, for the conversation to show under
// the tool call that runs them.
func (s *Session) TerminalOutput(sessionID, terminalID, out string, exit *acp.ExitStatus) {
	s.publish(EventTermOutput, TermOutput{Terminal: terminalID, Output: out, Exit: exit})
}

// keepImage stores an image the agent shows (in a message or a tool's
// result) as an attachment, before its event is told: who folds the event
// names the image by the hash of its bytes and reads it from there.
func (s *Session) keepImage(b *acp.ContentBlock) {
	if b == nil || b.Type != acp.BlockImage || b.Data == "" {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(b.Data)
	if err != nil {
		return
	}
	if _, err := s.m.SaveAttachment(raw, b.MimeType); err != nil {
		s.m.log.Warn("agent image not kept", "session", s.meta.ID, "err", err)
	}
}

// rememberCall keeps a tool call's latest fields: a permission request
// often carries only its id, title and input.
func (s *Session) rememberCall(tc acp.ToolCall) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.calls[tc.ToolCallID]
	if !ok && len(s.calls) >= 512 {
		clear(s.calls)
	}
	s.calls[tc.ToolCallID] = mergeCall(old, tc)
}

// mergeCall fills b's empty fields from a.
func mergeCall(a, b acp.ToolCall) acp.ToolCall {
	if b.Title == "" {
		b.Title = a.Title
	}
	if b.Kind == "" {
		b.Kind = a.Kind
	}
	if b.Status == "" {
		b.Status = a.Status
	}
	if len(b.Content) == 0 {
		b.Content = a.Content
	}
	if len(b.Locations) == 0 {
		b.Locations = a.Locations
	}
	if len(b.RawInput) == 0 || string(b.RawInput) == "{}" {
		b.RawInput = a.RawInput
	}
	if len(b.Meta) == 0 {
		b.Meta = a.Meta
	}
	return b
}

func (s *Session) knownCall(tc acp.ToolCall) acp.ToolCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.calls[tc.ToolCallID]; ok && tc.ToolCallID != "" {
		return mergeCall(old, tc)
	}
	return tc
}

// newApproval describes a request of this session.
func (s *Session) newApproval(meta Meta, typ string, tc acp.ToolCall, opts []acp.PermissionOption) *Approval {
	pm := meta.PermissionMode
	if pm == "" {
		pm = ModeAsk
	}
	a := &Approval{ID: newID(), Session: meta.ID, Type: typ, ToolCall: tc, Options: opts, Created: time.Now().UTC(),
		Agent: meta.Agent, AgentName: meta.AgentName, Node: meta.Node, PermissionMode: pm,
		Facts: ExtractFacts(tc, meta.Dir), ch: make(chan verdict, 1)}
	if a.Options == nil {
		a.Options = []acp.PermissionOption{}
	}
	s.m.approvalSvc.enrich(a)
	return a
}

// RequestPermission implements acp.Handler. The request is answered by
// the session's mode or a rule when they say so (never when the guard
// flags it); otherwise it waits in the queue until a client answers it
// or the turn is cancelled.
func (s *Session) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.PermissionOutcome, error) {
	s.askingCall(req.ToolCall.ToolCallID, 1) // opencalls.go
	out, err := s.requestPermission(ctx, req)
	s.askingCall(req.ToolCall.ToolCallID, -1)
	s.noteWriteAllowed(req, out) // askwrite.go
	return out, err
}

func (s *Session) requestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.PermissionOutcome, error) {
	meta := s.Meta()
	tc := s.knownCall(req.ToolCall)
	if len(req.Options) == 0 && asksSignIn(tc.Title) {
		s.signInAsked(tc.Title)
		return acp.Cancelled(), nil
	}
	a := s.newApproval(meta, ApprovalPermission, tc, req.Options)
	if q := choicesQuestion(a.Facts, tc, req.Options); q != nil {
		a.Type, a.Question = ApprovalQuestion, q
	} else if mr := s.agentModeRequest(a.Facts, tc, req.Options, a.PermissionMode); mr != nil {
		a.Type, a.Mode = ApprovalMode, mr
	} else if meta.PermissionMode != ModeBypass {
		// Under bypass nothing is called dangerous: everything runs.
		a.Danger = s.m.approvalSvc.guard.Check(a.Facts, guardScope(meta))
	}
	if meta.SideOf != "" || meta.Role == RoleSecretary || meta.Role == RoleAdvisor {
		v := decideSide(a)
		switch meta.Role {
		case RoleSecretary:
			v = decideSecretary(meta, a)
		case RoleAdvisor:
			v = decideAdvisor(meta, a)
		}
		s.publish(EventPermission, a)
		s.publish(EventResolved, v.res)
		return v.outcome, nil
	}
	if v := s.m.approvalSvc.decide(meta, a, s.agent, s.availModes()); v != nil {
		s.publish(EventPermission, a)
		s.publish(EventResolved, v.res)
		return v.outcome, nil
	}
	v, err := s.wait(ctx, a)
	if err != nil {
		return acp.Cancelled(), err
	}
	rejected := strings.HasPrefix(v.res.Kind, "reject")
	if a.Type == ApprovalMode && !rejected && v.mode != "" {
		s.agentGrant(a, v)
	} else if !rejected && s.isPlanApproval(a) {
		// Approving a plan ends planning: the session works in its working
		// mode and goes on (Codex has no option that says so).
		v.mode = cmp.Or(s.workMode(), ModeEdit)
		s.agentGrant(a, v)
	}
	if v.said != "" {
		s.addNote(answerNote(a, v.res.By, rejected, v.said))
	}
	return v.outcome, nil
}

// asksSignIn reports whether a question with nothing to pick asks the
// person to sign in to the program (Droid: "Sign in to Factory").
func asksSignIn(text string) bool {
	t := strings.ToLower(text)
	for _, w := range []string{"sign in", "sign-in", "signin", "log in", "login", "authenticate"} {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

// signInAsked ends the session on the program's question to sign in:
// nobody can answer it from here, so it would wait for ever. The error
// says what the program needs.
func (s *Session) signInAsked(asked string) {
	need := "its own account: sign in to it in a terminal first"
	if s.agent.SignIn != "" {
		need = s.agent.SignIn + ", even when wired to the pool"
	}
	err := fmt.Errorf("%s asked to sign in (%q): it needs %s", s.agent.Name, strings.TrimSpace(asked), need)
	go func() {
		s.publish(EventError, map[string]string{"message": err.Error()})
		s.setStatus(StatusError, err.Error())
		s.shutdown()
	}()
}

// agentGrant applies an approved request of the agent's own (e.g.
// ExitPlanMode) before the agent hears the answer: the agent switches
// itself to the option's mode, which Paddock then expects.
func (s *Session) agentGrant(a *Approval, v verdict) {
	avail := s.availModes()
	want := agentModeFor(s.agent, v.mode, avail)
	if pick([]string{v.outcome.OptionID}, avail) != "" {
		want = v.outcome.OptionID // the option is a mode id the agent switches to
	}
	s.mu.Lock()
	prev := s.meta.PermissionMode
	if prev == "" {
		prev = ModeAsk
	}
	s.meta.PermissionMode = v.mode
	if want != "" {
		s.wantMode = want
	}
	var g *ModeGrant
	if v.dur > 0 {
		g = &ModeGrant{Mode: v.mode, Previous: a.Mode.From, Reason: a.Mode.Reason, Approval: a.ID, Granted: time.Now().UTC()}
		g.Until = g.Granted.Add(v.dur)
		id := a.ID
		s.grantTimer = time.AfterFunc(v.dur, func() { _, _ = s.endGrant(id, "expire") })
	}
	s.meta.ModeGrant = g
	ev := ModeEvent{PermissionMode: v.mode, AgentMode: want, Previous: prev, Grant: g, Cause: "grant"}
	s.mu.Unlock()
	s.publish(EventMode, ev)
	s.save()
	s.redecidePending()
}

// wait queues a and waits for its answer (or ctx).
func (s *Session) wait(ctx context.Context, a *Approval) (verdict, error) {
	s.m.approvalSvc.addApproval(a)
	defer s.m.approvalSvc.removeApproval(a.ID)
	s.publish(EventPermission, a)
	s.mu.Lock()
	s.pending++
	s.mu.Unlock()
	s.setStatus(StatusWaiting, "")
	defer func() {
		s.mu.Lock()
		s.pending--
		left, stopped, running := s.pending, s.stopped, s.running
		s.mu.Unlock()
		defer s.poke() // a compaction the question held back runs now
		if left == 0 && !stopped {
			// A request withdrawn by a cancel can end after its turn has:
			// the session is idle then, not running.
			if running {
				s.setStatus(StatusRunning, "")
			} else {
				s.setStatus(StatusIdle, "")
			}
		}
	}()
	select {
	case v := <-a.ch:
		s.publish(EventResolved, v.res)
		return v, nil
	case <-ctx.Done():
		s.publish(EventResolved, Resolution{ID: a.ID, Type: a.Type, Outcome: "cancelled"})
		return verdict{}, ctx.Err()
	}
}

// Elicit implements acp.Elicitor: the agent's question waits in the queue
// like a permission request (rules and modes never answer it).
func (s *Session) Elicit(ctx context.Context, req acp.ElicitationRequest) (acp.ElicitationResponse, error) {
	meta := s.Meta()
	tc := s.knownCall(acp.ToolCall{ToolCallID: req.ToolCallID})
	if tc.Title == "" {
		tc.Title = req.Message
	}
	if req.URL == "" && (req.RequestedSchema == nil || len(req.RequestedSchema.Properties) == 0) && asksSignIn(req.Message) {
		s.signInAsked(req.Message)
		return acp.ElicitationResponse{Action: "cancel"}, nil
	}
	a := s.newApproval(meta, ApprovalQuestion, tc, nil)
	a.Question = questionFromElicitation(req)
	if meta.SideOf != "" || meta.Role == RoleSecretary || meta.Role == RoleAdvisor {
		// A side thread asks no one (decideSide), nor does the secretary:
		// it asks the person in its own reply; nor does an advisor, which
		// answers with what it can read.
		res := Resolution{ID: a.ID, Type: a.Type, Outcome: "decline", Auto: true, By: "side", Reason: "a side question asks no one; answer with what you can read"}
		switch meta.Role {
		case RoleSecretary:
			res.By, res.Reason = RoleSecretary, "the secretary asks the person in its own reply, not with a question card"
		case RoleAdvisor:
			res.By, res.Reason = RoleAdvisor, "the advisor asks no one: it answers with what it can read"
		}
		s.publish(EventPermission, a)
		s.publish(EventResolved, res)
		return acp.ElicitationResponse{Action: "decline"}, nil
	}
	v, err := s.wait(ctx, a)
	if err != nil {
		return acp.ElicitationResponse{Action: "cancel"}, err
	}
	if v.elicit == nil {
		return acp.ElicitationResponse{Action: "cancel"}, nil
	}
	if v.said != "" {
		s.addNote(answerNote(a, v.res.By, v.elicit.Action == "decline", v.said))
	}
	return *v.elicit, nil
}

// ElicitationComplete implements acp.Elicitor: a url question finished on
// the agent's side, so its card goes.
func (s *Session) ElicitationComplete(n acp.ElicitationComplete) {
	if n.ElicitationID == "" {
		return
	}
	id := s.Meta().ID
	hit := s.m.approvalSvc.takeElicitation(id, n.ElicitationID)
	if hit != nil {
		hit.ch <- verdict{elicit: &acp.ElicitationResponse{Action: "accept"}, res: Resolution{ID: hit.ID, Type: hit.Type, Outcome: "completed", By: "agent"}}
	}
}

// workMode is the mode an approved plan switches to.
func (s *Session) workMode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.meta.WorkMode != ModePlan {
		return s.meta.WorkMode
	}
	return ""
}

// isPlanApproval: a on a session in plan mode asks to carry out its plan
// (Claude Code's ExitPlanMode, Codex's implement-this-plan prompt).
func (s *Session) isPlanApproval(a *Approval) bool {
	s.mu.Lock()
	cur := s.meta.PermissionMode
	s.mu.Unlock()
	if cur != ModePlan {
		return false
	}
	t := strings.ToLower(a.ToolCall.Title)
	return a.Facts.Kind == "switch_mode" || strings.EqualFold(a.Facts.Tool, "ExitPlanMode") ||
		strings.Contains(t, "plan") && (strings.Contains(t, "implement") || strings.Contains(t, "execute") || strings.Contains(t, "proceed"))
}
