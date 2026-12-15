package sample

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"paddock/app/client"
)

func (m *Mock) AnswerWith(ctx context.Context, in client.AnswerInput) error {
	if client.IsProposalItem(in.ID) {
		return m.answerProposal(in) // secretary.go: the sample's proposals
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// One an agent handles: the person steps in.
	if j := slices.IndexFunc(m.st.ws.Routed, func(a client.Approval) bool { return a.ID == in.ID }); j >= 0 {
		m.st.ws.Routed = slices.Delete(m.st.ws.Routed, j, j+1)
		m.notify(client.Change{Kind: "workspace"})
		return nil
	}
	i := slices.IndexFunc(m.st.ws.Approvals, func(a client.Approval) bool { return a.ID == in.ID })
	if i < 0 {
		return fmt.Errorf("no pending approval %s", in.ID)
	}
	ap := m.st.ws.Approvals[i]
	if in.Scope != "" && (in.Decision == "allow_always" || in.Decision == "always") && ap.Kind != "mode" {
		r := ruleFor(ap, in.Scope, in.Pattern)
		r.ID = fmt.Sprintf("r-%d", time.Now().UnixNano())
		r.Decision = "allow"
		r.Created = time.Now().UTC().Truncate(time.Second)
		if a := m.agentLocked(ap.SessionID); a != nil {
			r.Agent = a.Program
			if in.Scope == "session" {
				r.Session = a.ID
			}
		}
		m.st.rules = append(m.st.rules, r)
	}
	if ap.Kind == "question" && len(in.Answers) > 0 {
		in.Decision = "allow_once"
		if d := m.st.sessions[ap.SessionID]; d != nil {
			var b strings.Builder
			for _, q := range ap.Questions {
				if a := in.Answers[q.ID]; len(a) > 0 {
					fmt.Fprintf(&b, "%s: %s\n", q.Text, strings.Join(a, ", "))
				}
			}
			d.Items = append(d.Items, client.Item{ID: fmt.Sprintf("%s-ans-%d", ap.SessionID, time.Now().UnixNano()), Kind: "user", Time: time.Now().UTC(), Text: strings.TrimSpace(b.String())})
		}
	}
	sid, err := m.answerLocked(in.ID, in.Decision, in.Reason)
	if err != nil {
		return err
	}
	// The new rule answers what else is waiting and matches it.
	m.applyRulesLocked()
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: sid})
	return nil
}

// ruleFor makes the rule "always allow" with a scope means.
func ruleFor(ap client.Approval, scope, pattern string) client.ApprovalRule {
	r := client.ApprovalRule{Tool: ap.Tool}
	switch scope {
	case "command":
		r.Pattern = ap.Command
	case "pattern":
		r.Pattern = pattern
		if r.Pattern == "" {
			r.Pattern = CommandPattern(ap.Command)
		}
	case "dir":
		r.Dir = ap.Dir
	case "session":
		r.Tool = ""
	}
	return r
}

// CommandPattern generalizes a command to its program and subcommand:
// "go test ./internal/auth/..." → "go test *".
func CommandPattern(cmd string) string {
	f := strings.Fields(cmd)
	switch {
	case len(f) == 0:
		return ""
	case len(f) == 1:
		return f[0]
	case strings.HasPrefix(f[1], "-") || strings.ContainsAny(f[1], "/.\"'"):
		return f[0] + " *"
	default:
		return f[0] + " " + f[1] + " *"
	}
}

// ruleMatches tells whether a rule answers an approval. Dangerous
// operations and mode requests never match: they always ask.
func ruleMatches(r client.ApprovalRule, ap client.Approval, a *client.Agent) bool {
	if ap.Danger || ap.Kind == "mode" || ap.Kind == "question" {
		return false
	}
	if r.Session != "" && r.Session != ap.SessionID {
		return false
	}
	if a != nil {
		if r.Agent != "" && r.Agent != a.Program {
			return false
		}
		if r.Device != "" && r.Device != a.Device {
			return false
		}
		if r.Project != "" && !strings.Contains(a.Dir+" "+a.Branch, r.Project) {
			return false
		}
	}
	if r.Tool != "" && r.Tool != ap.Tool {
		return false
	}
	if r.Dir != "" && !strings.HasPrefix(ap.Dir, r.Dir) {
		return false
	}
	if r.Pattern != "" {
		if ok, _ := path.Match(r.Pattern, ap.Command); !ok && r.Pattern != ap.Command && !(strings.HasSuffix(r.Pattern, " *") && strings.HasPrefix(ap.Command, strings.TrimSuffix(r.Pattern, "*"))) {
			return false
		}
	}
	return true
}

func (m *Mock) applyRulesLocked() {
	for _, ap := range slices.Clone(m.st.ws.Approvals) {
		a := m.agentLocked(ap.SessionID)
		for i, r := range m.st.rules {
			if ruleMatches(r, ap, a) {
				d := "allow_once"
				if r.Decision == "deny" {
					d = "reject_once"
				}
				if _, err := m.answerLocked(ap.ID, d, ""); err == nil {
					m.st.rules[i].Uses++
					m.notify(client.Change{Kind: "session", SessionID: ap.SessionID})
				}
				break
			}
		}
	}
}

func (m *Mock) AnswerBatch(ctx context.Context, ids []string, decision string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var errs []string
	for _, id := range ids {
		sid, err := m.answerLocked(id, decision, "")
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		m.notify(client.Change{Kind: "session", SessionID: sid})
	}
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func (m *Mock) ApprovalRules(ctx context.Context) ([]client.ApprovalRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.st.rules), nil
}

func (m *Mock) SaveApprovalRule(ctx context.Context, r client.ApprovalRule) (*client.ApprovalRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Decision != "allow" && r.Decision != "deny" {
		return nil, fmt.Errorf("a rule allows or denies, not %q", r.Decision)
	}
	if r.ID == "" {
		r.ID = fmt.Sprintf("r-%d", time.Now().UnixNano())
		r.Created = time.Now().UTC().Truncate(time.Second)
		m.st.rules = append(m.st.rules, r)
	} else {
		i := slices.IndexFunc(m.st.rules, func(o client.ApprovalRule) bool { return o.ID == r.ID })
		if i < 0 {
			return nil, fmt.Errorf("no rule %s", r.ID)
		}
		r.Uses, r.Created = m.st.rules[i].Uses, m.st.rules[i].Created
		m.st.rules[i] = r
	}
	m.applyRulesLocked()
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	return &r, nil
}

func (m *Mock) DeleteApprovalRule(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.rules, func(o client.ApprovalRule) bool { return o.ID == id })
	if i < 0 {
		return fmt.Errorf("no rule %s", id)
	}
	m.st.rules = slices.Delete(m.st.rules, i, i+1)
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) SetMode(ctx context.Context, sessionID, mode string, minutes int) error {
	base, off := strings.CutPrefix(mode, client.PlanOff)
	if off {
		mode = nonEmpty(base, "edits")
	}
	if !slices.Contains(client.Modes, mode) {
		return fmt.Errorf("unknown permission mode %q", mode)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(sessionID)
	if a == nil {
		return fmt.Errorf("no session %s", sessionID)
	}
	if mode == "plan" && a.Mode != "plan" {
		a.PlanOver = a.Mode
	} else if mode != "plan" {
		a.PlanOver = ""
	}
	a.Mode, a.ModeUntil = mode, time.Time{}
	if minutes > 0 {
		a.ModeUntil = time.Now().Add(time.Duration(minutes) * time.Minute).UTC().Truncate(time.Second)
	}
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: sessionID})
	return nil
}

// RevokeMode: the mock keeps no mode before a bypass; it returns to ask.
func (m *Mock) RevokeMode(ctx context.Context, sessionID string) error {
	return m.SetMode(ctx, sessionID, "ask", 0)
}
