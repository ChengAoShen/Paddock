package agentd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"paddock/internal/acp"
)

// Switching a session's permission mode: by the person, by a grant the
// agent asked for, or by the agent itself.

// modes the agent offers for the session (nil before it is ready).
func (s *Session) availModes() []acp.SessionMode {
	s.mu.Lock()
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
	if c == nil || sid == "" {
		return nil
	}
	if st := c.Modes(sid); st != nil {
		return st.AvailableModes
	}
	for _, o := range c.ConfigOptions(sid) {
		if o.Category == "mode" || o.ID == "mode" {
			var out []acp.SessionMode
			for _, v := range o.Flat() {
				out = append(out, acp.SessionMode{ID: v.Value, Name: v.Name})
			}
			return out
		}
	}
	return nil
}

// setMode switches the session to permission mode pm (or, when pm is not
// one, the agent's own mode id ownMode), sets the agent's ACP mode to
// match and publishes a "mode" event.
func (s *Session) setMode(ctx context.Context, pm, ownMode, cause string, grant *ModeGrant) (Meta, error) {
	avail := s.availModes()
	agentMode := ownMode
	if pm != "" {
		agentMode = agentModeFor(s.modeAgent(), pm, avail)
	} else if ownMode != "" {
		pm = unifiedFor(s.agent, ownMode, avail)
	}
	s.mu.Lock()
	c, sid, ready := s.client, s.meta.ACPSession, s.ready
	cur := s.meta.Mode
	s.mu.Unlock()
	if ready && c != nil && agentMode != "" && agentMode != cur {
		s.mu.Lock()
		s.wantMode = agentMode
		s.mu.Unlock()
		if err := c.SetMode(ctx, sid, agentMode); err != nil {
			return s.Meta(), fmt.Errorf("set the agent's mode %s: %w", agentMode, err)
		}
	}
	if ready && pm != "" && s.syncPlan(ctx, c, sid, pm) {
		s.publish(EventConfig, ConfigEvent{ConfigOptions: c.ConfigOptions(sid)})
	}
	s.mu.Lock()
	prev := s.meta.PermissionMode
	if pm != "" {
		s.meta.PermissionMode = pm
	}
	keepWorkMode(&s.meta, prev, pm)
	if agentMode != "" {
		s.meta.Mode = agentMode
		s.wantMode = agentMode
	}
	if grant == nil && s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	s.meta.ModeGrant = grant
	ev := ModeEvent{PermissionMode: s.meta.PermissionMode, AgentMode: s.meta.Mode, Previous: prev, Grant: grant, Cause: cause}
	s.mu.Unlock()
	s.publish(EventMode, ev)
	s.save()
	s.redecidePending()
	s.bypassChanged() // programquirks.go
	return s.Meta(), nil
}

// keepWorkMode remembers, as the plan switch goes on, the mode it goes
// back to when it goes off (Meta.WorkMode): the mode the session was in.
func keepWorkMode(meta *Meta, prev, pm string) {
	if pm == ModePlan && prev != ModePlan && prev != "" {
		meta.WorkMode = prev
	}
}

// redecidePending answers the session's waiting permission requests that
// its mode now answers: switched to bypass while cards wait, they go
// ahead instead of still asking the person. What the guard flags, the
// agent's questions and mode requests keep waiting (decide never answers
// them). Only allows are applied: a card the person was asked is never
// refused by a later switch (to plan, or by a reject rule) behind their
// back. The take before the send is the same claim AnswerWith makes, so
// a click at the same moment cannot answer twice.
func (s *Session) redecidePending() {
	meta := s.Meta()
	avail := s.availModes()
	list := s.m.approvalSvc.pendingPermissions(meta.ID)
	for _, a := range list {
		v := s.m.approvalSvc.decide(meta, a, s.modeAgent(), avail)
		if v == nil || !strings.HasPrefix(v.res.Kind, "allow") || s.m.approvalSvc.takeApproval(a.ID) == nil {
			continue
		}
		a.ch <- *v
	}
}

// grant switches to mode for d (0: until the task ends or revoke).
func (s *Session) grant(ctx context.Context, mode string, d time.Duration, reason, approval string) (Meta, error) {
	s.mu.Lock()
	prev := s.meta.PermissionMode
	if g := s.meta.ModeGrant; g != nil {
		prev = g.Previous // a new grant replaces the old one; back to where it all started
	}
	if s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	s.mu.Unlock()
	if prev == "" || prev == mode {
		// A limit on the mode already on ends it: back to ask, as a
		// revoke of it does, not back to the same mode for good.
		prev = ModeAsk
	}
	g := &ModeGrant{Mode: mode, Previous: prev, Reason: reason, Approval: approval, Granted: time.Now().UTC()}
	if d > 0 {
		g.Until = g.Granted.Add(d)
	}
	meta, err := s.setMode(ctx, mode, "", "grant", g)
	if err != nil {
		return meta, err
	}
	if d > 0 {
		s.mu.Lock()
		s.grantTimer = time.AfterFunc(d, func() { s.endGrant(approval, "expire") })
		s.mu.Unlock()
	}
	return meta, nil
}

// endGrant switches back from a grant (approval "" ends any).
func (s *Session) endGrant(approval, cause string) (Meta, error) {
	s.mu.Lock()
	g := s.meta.ModeGrant
	stopped := s.stopped
	if g == nil || (approval != "" && g.Approval != approval) || stopped {
		s.mu.Unlock()
		return s.Meta(), nil
	}
	if s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.setMode(ctx, g.Previous, "", cause, nil)
}

// dropGrant forgets a grant without asking the agent (the session is
// stopping or restarting: it comes back in the previous mode).
func (m *Manager) dropGrant(meta *Meta) {
	if g := meta.ModeGrant; g != nil {
		meta.PermissionMode = g.Previous
		meta.ModeGrant = nil
	}
}

// agentModeUpdate handles current_mode_update (on the read loop: no
// calls to the agent here). A mode the agent switched to by itself (its
// own UI, ExitPlanMode answered elsewhere) updates the permission mode;
// under Paddock enforcement the agent is then put back in its asking mode.
func (s *Session) agentModeUpdate(id string) {
	s.mu.Lock()
	if id == s.wantMode || s.client == nil {
		s.meta.Mode = id
		s.mu.Unlock()
		return
	}
	s.meta.Mode = id
	s.mu.Unlock()
	avail := s.availModes()
	pm := unifiedFor(s.agent, id, avail)
	s.mu.Lock()
	prev := s.meta.PermissionMode
	if pm != "" {
		s.meta.PermissionMode = pm
	}
	keepWorkMode(&s.meta, prev, pm)
	if s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	s.meta.ModeGrant = nil
	want := ""
	if pm != "" {
		want = agentModeFor(s.modeAgent(), pm, avail)
	}
	if want == "" {
		want = id
	}
	s.wantMode = want
	ev := ModeEvent{PermissionMode: s.meta.PermissionMode, AgentMode: id, Previous: prev, Cause: "agent"}
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
	s.publish(EventMode, ev)
	s.redecidePending() // answers on channels only: no call to the agent here
	if want != id {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := c.SetMode(ctx, sid, want); err == nil {
				s.mu.Lock()
				s.meta.Mode = want
				s.mu.Unlock()
			}
			s.save()
		}()
	} else {
		s.save()
	}
}

// planOptionUpdate follows the agent's own planning switch (Codex's
// collaboration mode, ModeMap.PlanOption) when the agent or its own UI
// changes it: on, the plan switch goes on over the session's mode; off,
// the session goes back to that mode. On the read loop: the switch runs
// apart, as it calls the agent.
func (s *Session) planOptionUpdate(opts []acp.ConfigOption) {
	if s.agent.Modes == nil || s.agent.Modes.PlanOption == nil {
		return
	}
	po := s.agent.Modes.PlanOption
	for _, o := range opts {
		if o.ID != po.ID {
			continue
		}
		s.mu.Lock()
		pm := s.meta.PermissionMode
		s.mu.Unlock()
		to := ""
		switch cur := o.Current(); {
		case cur == po.On && pm != ModePlan:
			to = ModePlan
		case cur == po.Off && pm == ModePlan:
			to = cmp.Or(s.workMode(), ModeEdit)
		}
		if to != "" {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				_, _ = s.setMode(ctx, to, "", "agent", nil)
			}()
		}
		return
	}
}

// SetMode switches a session's permission mode (see ModeSetRequest). A
// session that is not running keeps it for when it runs again.
func (m *Manager) SetMode(ctx context.Context, id string, req ModeSetRequest) (Meta, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return Meta{}, err
		}
		var meta Meta
		if err := api.Do(ctx, "POST", "/v1/sessions/"+local+"/mode", req, &meta); err != nil {
			return meta, err
		}
		return remoteMeta(id, meta, m), nil
	}
	if req.Plan != nil {
		return m.setPlan(ctx, id, *req.Plan, NormalizeMode(req.Mode))
	}
	pm := NormalizeMode(req.Mode)
	if pm == "" && strings.TrimSpace(req.Mode) == "" {
		return Meta{}, errors.New("no mode (ask, edit, plan, auto, bypass, or the agent's own mode id)")
	}
	d, err := ParseGrant(req.Duration)
	if err != nil {
		return Meta{}, err
	}
	if s := m.get(id); s != nil {
		if d > 0 || req.Reason != "" && req.Duration != "" {
			if pm == "" {
				return Meta{}, errors.New("a temporary mode must be one of ask, edit, plan, auto, bypass")
			}
			return s.grant(ctx, pm, d, req.Reason, "")
		}
		if pm != "" {
			return s.setMode(ctx, pm, "", "set", nil)
		}
		return s.setMode(ctx, "", req.Mode, "set", nil)
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return Meta{}, fmt.Errorf("no session %s", id)
	}
	if d > 0 {
		return Meta{}, errors.New("session is not running; a temporary mode needs a running session")
	}
	if pm != "" {
		meta.PermissionMode = pm
	} else {
		meta.Mode = req.Mode
		if a, ok := m.reg.Get(meta.Agent); ok {
			meta.PermissionMode = unifiedFor(a, req.Mode, nil)
		}
	}
	meta.ModeGrant = nil
	if err := m.store.Save(meta); err != nil {
		return meta, err
	}
	return m.Session(id)
}

// setPlan turns the plan switch on or off. On, it remembers the mode to go
// back to (base, else the mode the session is in); off, the session goes
// back to that mode (base, when given, instead) without asking anyone.
func (m *Manager) setPlan(ctx context.Context, id string, on bool, base string) (Meta, error) {
	if base == ModePlan {
		base = ""
	}
	if s := m.get(id); s != nil {
		if on {
			meta, err := s.setMode(ctx, ModePlan, "", "set", nil)
			if err != nil || base == "" {
				return meta, err
			}
			s.mu.Lock()
			s.meta.WorkMode = base
			s.mu.Unlock()
			s.save()
			return s.Meta(), nil
		}
		return s.setMode(ctx, cmp.Or(base, s.workMode(), ModeEdit), "", "plan_off", nil)
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return Meta{}, fmt.Errorf("no session %s", id)
	}
	if on {
		if meta.PermissionMode != ModePlan {
			meta.WorkMode = cmp.Or(base, meta.PermissionMode)
		} else if base != "" {
			meta.WorkMode = base
		}
		meta.PermissionMode = ModePlan
	} else {
		meta.PermissionMode = cmp.Or(base, workModeOf(meta), ModeEdit)
	}
	meta.Mode, meta.ModeGrant = "", nil
	if err := m.store.Save(meta); err != nil {
		return meta, err
	}
	return m.Session(id)
}

// workModeOf is the mode meta's plan switch goes back to ("" when none
// was kept).
func workModeOf(meta Meta) string {
	if w := NormalizeMode(meta.WorkMode); w != ModePlan {
		return w
	}
	return ""
}

// RevokeMode ends a session's mode grant now (back to the mode before).
func (m *Manager) RevokeMode(ctx context.Context, id string) (Meta, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return Meta{}, err
		}
		var meta Meta
		if err := api.Do(ctx, "POST", "/v1/sessions/"+local+"/mode/revoke", struct{}{}, &meta); err != nil {
			return meta, err
		}
		return remoteMeta(id, meta, m), nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return Meta{}, err
	}
	if s.Meta().ModeGrant == nil {
		return s.Meta(), errors.New("no temporary mode to revoke")
	}
	return s.endGrant("", "revoke")
}

// EndTask tells agentd a session's task is done: a mode grant ends.
func (m *Manager) EndTask(ctx context.Context, id string) {
	if m.remote(id) != nil {
		if api, local, err := m.nodeAPI(id); err == nil {
			_ = api.Do(ctx, "POST", "/v1/sessions/"+local+"/mode/revoke?cause=task_done", struct{}{}, nil)
		}
		return
	}
	if s := m.get(id); s != nil {
		_, _ = s.endGrant("", "task_done")
	}
}

// RequestMode asks the person for a mode on behalf of the session's agent
// (request_mode): a "mode" item waits in the queue until answered (or ctx
// ends); approved, the session switches and switches back when the
// duration ends, the task ends, or the grant is revoked.
func (m *Manager) RequestMode(ctx context.Context, id string, req ModeAskRequest) (ModeResult, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return ModeResult{}, err
		}
		var out ModeResult
		err = api.Do(ctx, "POST", "/v1/sessions/"+local+"/mode/request", req, &out)
		if out.Approval != "" {
			if meta, err := m.Session(id); err == nil && meta.Node != "" {
				out.Approval = meta.Node + "_" + out.Approval
			}
		}
		return out, err
	}
	pm := NormalizeMode(req.Mode)
	if pm == "" {
		return ModeResult{}, fmt.Errorf("unknown mode %q (ask, edit, plan, auto, bypass)", req.Mode)
	}
	if _, err := ParseGrant(req.Duration); err != nil {
		return ModeResult{}, err
	}
	s, err := m.mustLive(id)
	if err != nil {
		return ModeResult{}, err
	}
	meta := s.Meta()
	cur := meta.PermissionMode
	if cur == "" {
		cur = ModeAsk
	}
	if cur == pm && meta.ModeGrant == nil {
		return ModeResult{Approved: true, Mode: pm, Reason: "already in this mode"}, nil
	}
	a := &Approval{ID: newID(), Session: meta.ID, Type: ApprovalMode, Created: time.Now().UTC(),
		Agent: meta.Agent, AgentName: meta.AgentName, Node: meta.Node, PermissionMode: cur,
		ToolCall: acp.ToolCall{ToolCallID: "request_mode-" + newID(), Title: "Switch to " + pm + " mode", Kind: "switch_mode"},
		Options:  []acp.PermissionOption{{OptionID: "approve", Name: "Approve", Kind: acp.AllowOnce}, {OptionID: "deny", Name: "Deny", Kind: acp.RejectOnce}},
		Mode:     &ModeRequest{Mode: pm, From: cur, Reason: req.Reason, Duration: req.Duration, Source: "tool"},
		ch:       make(chan verdict, 1)}
	a.Facts.Kind, a.Facts.Title = "switch_mode", a.ToolCall.Title
	m.approvalSvc.enrich(a)
	var v verdict
	if lowersMode(cur, pm) {
		// A lower mode under auto or bypass asks nobody: it is switched to
		// at once, as an approval would (a grant, back when it ends).
		d, _ := ParseGrant(req.Duration)
		v = verdict{outcome: acp.Selected("approve"), mode: pm, dur: d,
			res: Resolution{ID: a.ID, Type: a.Type, Outcome: "selected", OptionID: "approve", Kind: acp.AllowOnce, Auto: true, By: "lower_mode", Reason: "a lower mode asks nobody", Mode: pm}}
		s.publish(EventPermission, a)
		s.publish(EventResolved, v.res)
	} else if v, err = s.wait(ctx, a); err != nil {
		return ModeResult{Approval: a.ID}, err
	}
	out := ModeResult{Approval: a.ID, Mode: cur}
	if v.outcome.OptionID != "approve" {
		out.Reason = v.res.Reason
		return out, nil
	}
	gm, err := s.grant(context.Background(), v.mode, v.dur, req.Reason, a.ID)
	if err != nil {
		return out, err
	}
	out.Approved, out.Mode = true, v.mode
	if g := gm.ModeGrant; g != nil && !g.Until.IsZero() {
		u := g.Until
		out.Until = &u
	}
	return out, nil
}

// modeVerdict answers a mode item: approve (optionally with another mode
// or duration) or reject.
func (m *Manager) modeVerdict(a *Approval, req AnswerRequest, v verdict) (verdict, error) {
	mr := a.Mode
	if mr == nil {
		return v, errors.New("not a mode request")
	}
	if isReject(req.Decision) {
		o, ok := acp.PickOption(a.Options, acp.RejectOnce)
		if !ok {
			return v, errors.New("this request cannot be rejected")
		}
		v.outcome = acp.Selected(o.OptionID)
		v.res.Outcome, v.res.OptionID, v.res.Kind = "selected", o.OptionID, o.Kind
		return v, nil
	}
	mode := mr.Mode
	if req.Mode != "" {
		if mode = NormalizeMode(req.Mode); mode == "" {
			return v, fmt.Errorf("unknown mode %q", req.Mode)
		}
	}
	dur := mr.Duration
	if req.Duration != "" {
		dur = req.Duration
	}
	d, err := ParseGrant(dur)
	if err != nil {
		return v, err
	}
	v.mode, v.dur = mode, d
	optID := ""
	if mr.Source == "tool" {
		optID = "approve"
	} else {
		// The agent's own request: pick its option for that mode (under
		// Paddock enforcement the asking one; Paddock applies the rest).
		// Edit and bypass are the program's own unless Paddock enforces
		// them (a config-wired program through the gateway, a Codex
		// session a reject rule could reach); auto is Paddock's for a
		// program without one, and for Claude Code and Codex through the
		// pool (PaddockAuto: their own asks a model).
		ownModes, paddockAuto := false, false
		if s := m.get(a.Session); s != nil {
			if ma := s.modeAgent(); ma.Modes != nil {
				ownModes, paddockAuto = ma.Modes.OwnModes, ma.Modes.PaddockAuto
			}
		}
		if (mode == ModeEdit || mode == ModeBypass) && !ownModes || mode == ModeAuto && (mr.Options[ModeAuto] == "" || paddockAuto) {
			optID = mr.Options[ModeAsk] // Paddock is the auto mode
		}
		if optID == "" {
			optID = mr.Options[mode]
		}
		if optID == "" && mode == mr.From {
			if o, ok := acp.PickOption(a.Options, acp.RejectOnce); ok {
				optID = o.OptionID // e.g. "No, keep planning"
			}
		}
		if optID == "" {
			if o, ok := acp.PickOption(a.Options, normDecision(req.Decision)); ok {
				optID = o.OptionID
			}
		}
	}
	for _, o := range a.Options {
		if o.OptionID == optID {
			v.outcome = acp.Selected(o.OptionID)
			v.res.Outcome, v.res.OptionID, v.res.Kind, v.res.Mode = "selected", o.OptionID, o.Kind, mode
			if d > 0 {
				u := time.Now().UTC().Add(d)
				v.res.Until = &u
			}
			return v, nil
		}
	}
	return v, fmt.Errorf("no option for mode %s", mode)
}

// agentModeRequest reads the agent's own mode request (kind switch_mode,
// Claude Code's ExitPlanMode / EnterPlanMode): which permission mode
// each option leads to.
func (s *Session) agentModeRequest(f Facts, tc acp.ToolCall, opts []acp.PermissionOption, cur string) *ModeRequest {
	if f.Kind != "switch_mode" && !strings.EqualFold(f.Tool, "ExitPlanMode") && !strings.EqualFold(f.Tool, "EnterPlanMode") {
		return nil
	}
	mr := &ModeRequest{From: cur, Source: "agent", Options: map[string]string{}}
	var in struct {
		Plan string `json:"plan"`
	}
	_ = json.Unmarshal(tc.RawInput, &in)
	mr.Reason = in.Plan
	if mr.Reason == "" {
		mr.Reason = tc.Title
	}
	enter := strings.EqualFold(f.Tool, "EnterPlanMode")
	avail := s.availModes()
	for _, o := range opts {
		if strings.HasPrefix(o.Kind, "reject") {
			continue
		}
		id := strings.ToLower(o.OptionID + " " + o.Name)
		pm := ""
		switch {
		case enter:
			pm = ModePlan
		case strings.Contains(id, "bypass"):
			pm = ModeBypass
		case strings.Contains(id, "accept"):
			pm = ModeEdit
		case strings.Contains(id, "auto") && len(s.agent.Modes.List(ModeAuto)) > 0:
			pm = ModeAuto // Claude Code's exit-plan-auto
		case strings.Contains(id, "auto"):
			pm = ModeEdit
		case strings.Contains(id, "default") || strings.Contains(id, "manual"):
			pm = ModeAsk
		default:
			pm = unifiedFor(s.agent, o.OptionID, avail)
		}
		if strings.Contains(id, "clear") {
			continue // keep the context
		}
		if pm != "" {
			if _, ok := mr.Options[pm]; !ok {
				mr.Options[pm] = o.OptionID
			}
			if mr.Mode == "" {
				mr.Mode = pm
			}
		}
	}
	if mr.Mode == "" {
		mr.Mode = ModeAsk
		if enter {
			mr.Mode = ModePlan
		}
	}
	return mr
}

// remoteMeta is a node's Meta as the Hub shows it.
func remoteMeta(id string, meta Meta, m *Manager) Meta {
	if hub, err := m.Session(id); err == nil {
		meta.Node = hub.Node
	}
	meta.ID, meta.MCP = id, nil
	return meta
}
