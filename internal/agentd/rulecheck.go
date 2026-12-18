package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
)

// Reject rules hold in every mode (the owner's decision, 2026-12-16), also
// when the program runs its own edit or bypass mode and so asks Paddock
// nothing for what the mode allows:
//
//   - Claude Code asks from a PreToolUse hook (native/claude rulehook.go,
//     acp.RuleCheckMethod), which runs in -p and in its interactive mode,
//     under bypassPermissions too. Only reject rules answer it: an allow
//     rule never lets more run than the mode does.
//   - Codex's app-server has no per-session way for Paddock to be asked
//     under its own workspace-write or full-access (docs/权限与通讯.md), so
//     a Codex session a reject rule could reach is run with Paddock
//     enforcing its modes (Session.enforce), decided as it starts and again
//     whenever a rule is added or removed. So is a Claude Code session
//     whose settings turn hooks off.

// RuleCheck implements acp.RuleChecker: does a reject rule refuse this
// tool call? A refusal shows in the conversation as a request a rule
// answered.
func (s *Session) RuleCheck(ctx context.Context, req acp.RuleCheckRequest) (acp.RuleCheckResponse, error) {
	meta := s.Meta()
	if GrantsOf(meta).AsksNoOne {
		return acp.RuleCheckResponse{}, nil // a Bot's requests are decideGranted's
	}
	rs := s.m.approvalSvc.ruleStore()
	if rs == nil {
		return acp.RuleCheckResponse{}, nil
	}
	rules, err := rs.ApprovalRules()
	if err != nil {
		return acp.RuleCheckResponse{Reach: true}, nil
	}
	reach := s.m.rejectCouldReach(meta)
	a := s.newApproval(meta, ApprovalPermission, s.knownCall(req.ToolCall), []acp.PermissionOption{{OptionID: "reject", Name: "Reject", Kind: acp.RejectOnce}})
	r, ok := matchRules(rules, subjectOf(*a, meta))
	if !ok || r.Decision != "reject" {
		return acp.RuleCheckResponse{Reach: reach}, nil
	}
	_ = rs.TouchApprovalRule(r.ID)
	s.publish(EventPermission, a)
	s.publish(EventResolved, Resolution{ID: a.ID, Type: a.Type, Outcome: "selected", OptionID: "reject", Kind: acp.RejectOnce,
		Auto: true, By: "rule", Reason: "rule " + r.ID, Rule: r.ID})
	return acp.RuleCheckResponse{Reject: true, Rule: r.ID, Message: "A Paddock rule the person set refuses this (rule " + r.ID + ").", Reach: true}, nil
}

// mustEnforce reports whether Paddock, not the program, runs session
// meta's edit and bypass modes so a reject rule holds: the program runs
// its own (Claude Code, Codex, Droid direct) but cannot ask Paddock before
// what they let run (Codex, Droid; Claude Code with hooks off), and a
// reject rule could reach the session. A program whose asking mode is
// read-only (Devin) is left its own modes: Paddock enforcing them would
// keep it from editing at all (docs/AGENTS.md).
func (m *Manager) mustEnforce(a Agent, meta Meta) bool {
	if a.Modes == nil || !a.Modes.OwnModes || a.Modes.AskReadOnly {
		return false
	}
	if a.Native == "claude" && !claudeHooksOff(meta) {
		return false // its PreToolUse hook asks
	}
	return m.rejectCouldReach(meta)
}

// claudeHooksOff reports whether Claude Code, for session meta, runs with
// hooks turned off (disableAllHooks): in the settings the session was
// given, the person's own settings.json, or the project's
// .claude/settings.json or settings.local.json. The files are only read.
func claudeHooksOff(meta Meta) bool {
	if meta.Settings != nil && meta.Settings.HooksOff {
		return true
	}
	files := []string{agentcfg.Find("claude").Files(agentcfg.System()).Config}
	if meta.Dir != "" {
		files = append(files, filepath.Join(meta.Dir, ".claude", "settings.json"), filepath.Join(meta.Dir, ".claude", "settings.local.json"))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var v struct {
			DisableAllHooks bool `json:"disableAllHooks"`
		}
		if json.Unmarshal(b, &v) == nil && v.DisableAllHooks {
			return true
		}
	}
	return false
}

// rejectCouldReach: a reject rule's scope (agent, device, session,
// project) does not rule session meta out. What a rule matches (tool,
// command, path, URL) is not looked at: any call could.
func (m *Manager) rejectCouldReach(meta Meta) bool {
	if GrantsOf(meta).AsksNoOne {
		return false
	}
	rs := m.approvalSvc.ruleStore()
	if rs == nil {
		return false
	}
	rules, err := rs.ApprovalRules()
	if err != nil {
		return true // can't tell: Paddock enforces
	}
	dev := meta.Node
	if dev == "" {
		dev = "local"
	}
	eq := func(want, have string) bool { return want == "" || want == "*" || strings.EqualFold(want, have) }
	for _, r := range rules {
		if r.Decision != "reject" || !eq(r.Agent, meta.Agent) || !eq(r.Device, dev) || !eq(r.Session, meta.ID) {
			continue
		}
		// a project given as a path the session is not in; a project id,
		// team or task may be the session's (the team layer knows)
		if r.Project != "" && r.Project != "*" && filepathAbs(r.Project) &&
			!(meta.Checkout != "" && samePath(r.Project, meta.Checkout)) && !(meta.Dir != "" && within(meta.Dir, r.Project)) {
			continue
		}
		return true
	}
	return false
}

// rulesChanged decides again, for every live session, whether Paddock
// enforces its modes (a reject rule added or removed), and puts the
// program in the mode that follows.
func (m *Manager) rulesChanged() {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.live))
	for _, s := range m.live {
		list = append(list, s)
	}
	m.mu.Unlock()
	for _, s := range list {
		want := m.mustEnforce(s.agent, s.Meta())
		if s.enforce.Swap(want) != want {
			go s.reapplyMode()
		}
	}
}

// reapplyMode sets the program's mode again for the session's permission
// mode, as modeAgent now maps it (only edit and bypass change).
func (s *Session) reapplyMode() {
	meta := s.Meta()
	pm := meta.PermissionMode
	if pm != ModeEdit && pm != ModeBypass {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.setMode(ctx, pm, "", "rules", meta.ModeGrant); err != nil {
		s.m.log.Warn("setting the mode again after a rule changed", "session", meta.ID, "err", err)
	}
}
